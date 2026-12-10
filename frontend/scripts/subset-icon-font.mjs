// subset-icon-font writes the Material Symbols font the UI serves into
// src/styles/generated/. It is the SPA's script, cut down to the icons this UI
// shows: the package's variable font is 4 MB, and the SPA's subset, which
// keeps every icon, still 330 kB; this one is a few kB, which matters for a
// UI embedded in the server binary. Weight, grade and optical size are pinned
// to the values the UI uses (400, 0, 24), leaving FILL. It runs before
// `npm run dev` and `npm run build`, and only when the font, the icon list or
// this script changed.
//
// Icons are ligatures of their names. Subsetting by the letters alone would
// keep every ligature those letters can form, so the font is cut to the
// letters plus each icon's own code point, without the layout closure; the
// ligatures to the kept icons are all that remain.
import { mkdirSync, readFileSync, statSync, writeFileSync } from 'node:fs';
import { dirname, join } from 'node:path';
import { fileURLToPath } from 'node:url';
import fontverter from 'fontverter';
import * as hb from 'harfbuzzjs';
import subsetFont from 'subset-font';

const ui = join(dirname(fileURLToPath(import.meta.url)), '..');
const source = join(ui, 'node_modules/material-symbols/material-symbols-outlined.woff2');
const iconList = join(ui, 'src/components/symbols/iconNames.ts');
const out = join(ui, 'src/styles/generated/material-symbols-outlined.woff2');

const mtime = (f) => {
  try {
    return statSync(f).mtimeMs;
  } catch {
    return 0;
  }
};

if ([source, iconList, fileURLToPath(import.meta.url)].every((f) => mtime(out) > mtime(f)))
  process.exit(0);

const list = readFileSync(iconList, 'utf8');
const names = [...list.slice(list.indexOf('[')).matchAll(/'([a-z0-9_]+)'/g)].map((m) => m[1]);
if (names.length === 0) throw new Error(`subset-icon-font: no icon names in ${iconList}`);

const woff2 = readFileSync(source);
const font = new hb.Font(new hb.Face(new hb.Blob(await fontverter.convert(woff2, 'sfnt'))));

const glyphsOf = (text) => {
  const buffer = new hb.Buffer();
  buffer.addText(text);
  buffer.guessSegmentProperties();
  hb.shape(font, buffer);
  return buffer.getGlyphInfos().map((info) => info.codepoint);
};

const codePointOf = new Map();
for (const codePoint of font.face.collectUnicodes()) {
  const glyph = font.nominalGlyph(codePoint);
  if (glyph !== undefined && !codePointOf.has(glyph)) codePointOf.set(glyph, codePoint);
}

const codePoints = names.map((name) => {
  const glyphs = glyphsOf(name);
  const codePoint = glyphs.length === 1 ? codePointOf.get(glyphs[0]) : undefined;
  if (codePoint === undefined) throw new Error(`subset-icon-font: "${name}" is not an icon`);
  return codePoint;
});

const text = 'abcdefghijklmnopqrstuvwxyz0123456789_' + String.fromCodePoint(...codePoints);
const subset = await subsetFont(woff2, text, {
  targetFormat: 'woff2',
  variationAxes: { wght: 400, GRAD: 0, opsz: 24 },
  noLayoutClosure: true,
});
mkdirSync(dirname(out), { recursive: true });
writeFileSync(out, subset);
console.log(`subset-icon-font: ${names.length} icons, ${(subset.length / 1024).toFixed(1)} kB`);
