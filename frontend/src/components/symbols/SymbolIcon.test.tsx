import { describe, expect, it } from 'vitest';
import type { ReactElement } from 'react';
import { renderToStaticMarkup } from 'react-dom/server';
import SymbolIcon from './SymbolIcon';

/**
 * The icon's own element. On the server, emotion renders its <style> elements
 * next to it, so the span is picked out rather than the styles stripped.
 */
const render = (icon: ReactElement) =>
  renderToStaticMarkup(icon).match(/<span[^>]*>[^<]*<\/span>/)?.[0] ?? '';

describe('SymbolIcon', () => {
  it('renders the icon name as a ligature of the bundled font, hidden from screen readers', () => {
    const html = render(<SymbolIcon name="delete" />);
    expect(html).toMatch(
      /^<span class="material-symbols-outlined [^"]*" aria-hidden="true">delete<\/span>$/,
    );
  });

  it("sizes the icon with MUI's fontSize classes", () => {
    const html = render(<SymbolIcon name="close" fontSize="small" />);
    expect(html).toContain('MuiIcon-fontSizeSmall');
  });

  it('passes a color through as a style', () => {
    const html = renderToStaticMarkup(<SymbolIcon name="refresh" style={{ color: '#1976d2' }} />);
    expect(html).toContain('style="color:#1976d2"');
  });
});
