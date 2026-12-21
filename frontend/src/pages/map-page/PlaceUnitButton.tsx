import { useState } from 'react';
import { IconButton, ListItemText, Menu, MenuItem } from '@mui/material';
import type { Unit } from '../../api/types';
import SymbolIcon from '../../components/symbols/SymbolIcon';

interface Props {
  /** The units without a position, in the order to list them. */
  units: Unit[];
  /** Called with the unit picked, whose position the next click on the map sets. */
  onPick: (unit: Unit) => void;
  className?: string;
  /** Where the menu renders, so it still shows while the page is fullscreen. */
  container: () => HTMLElement | null;
}

/** A map control listing the units without a position, which have no marker
 * to open the context menu on, to place one of them on the map. */
export default function PlaceUnitButton({ units, onPick, className, container }: Props) {
  const [anchor, setAnchor] = useState<HTMLElement | null>(null);

  const pick = (unit: Unit) => {
    setAnchor(null);
    onPick(unit);
  };

  return (
    <>
      <IconButton
        size="small"
        className={className}
        aria-label="Place a unit without a position"
        title="Place a unit without a position"
        aria-haspopup="menu"
        onClick={(e) => setAnchor(e.currentTarget)}
      >
        <SymbolIcon name="add_location_alt" fontSize="small" />
      </IconButton>
      <Menu
        open={anchor !== null}
        container={container}
        anchorEl={anchor}
        onClose={() => setAnchor(null)}
        anchorOrigin={{ vertical: 'bottom', horizontal: 'left' }}
        slotProps={{ paper: { className: 'map-page__place-menu' } }}
      >
        {units.map((u) => (
          // Synced units can only be moved on the instance they come from.
          <MenuItem key={u.id} onClick={() => pick(u)} disabled={u.syncedFrom !== null}>
            <ListItemText
              primary={u.name}
              secondary={u.syncedFrom ? `Synced from ${u.syncedFrom.name}` : undefined}
            />
          </MenuItem>
        ))}
      </Menu>
    </>
  );
}
