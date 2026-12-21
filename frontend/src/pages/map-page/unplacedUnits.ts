import type { Unit } from '../../api/types';
import { sortBy } from '../../lib/sort';

/** The units without a position, by name: the ones the map can't show and
 * offers to place instead. */
export function unplacedUnits(units: Unit[]): Unit[] {
  return sortBy(
    units.filter((u) => u.position === null),
    'asc',
    (u) => u.name,
    (u) => u.id,
  );
}
