import { Icon, type IconProps } from '@mui/material';
import type { IconName } from './iconNames';

/** A Material Symbols icon. MUI's Icon sizes and colors it like the SVG icons
 * it replaces (`fontSize="small"`, `color`); the font is bundled with the UI
 * (src/styles/symbols.css), and the icon is hidden from screen readers. */
export default function SymbolIcon({
  name,
  ...props
}: { name: IconName } & Omit<IconProps, 'children' | 'baseClassName'>) {
  return (
    <Icon baseClassName="material-symbols-outlined" {...props}>
      {name}
    </Icon>
  );
}
