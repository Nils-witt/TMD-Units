import type { MaterialSymbol } from 'material-symbols';

// Every icon the UI shows. scripts/subset-icon-font.mjs reads this list and
// keeps only these icons in the font, so an icon missing here renders as its
// name: SymbolIcon's `name` only accepts these.
export const ICON_NAMES = [
  'add',
  'add_location_alt',
  'close',
  'content_copy',
  'delete',
  'download',
  'location_on',
  'login',
  'menu',
  'refresh',
  'route',
  'tune',
  'upload',
] as const satisfies readonly MaterialSymbol[];

export type IconName = (typeof ICON_NAMES)[number];
