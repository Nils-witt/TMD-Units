import { describe, expect, it } from 'vitest';
import type { Position, Unit } from '../../api/types';
import { unplacedUnits } from './unplacedUnits';

const somewhere: Position = {
  lat: 50.7,
  lon: 7.1,
  height: null,
  accuracy: null,
  speed: null,
  course: null,
  timestamp: '2026-12-21T10:00:00Z',
};

function unit(id: string, name: string, position: Position | null): Unit {
  return {
    id,
    name,
    position,
    status: null,
    symbol: null,
    tacticalName: null,
    attributes: [],
    createdAt: '2026-12-21T09:00:00Z',
    updatedAt: '2026-12-21T09:00:00Z',
    createdBy: null,
    updatedBy: null,
    syncedFrom: null,
    groups: [],
    requests: [],
  };
}

describe('unplacedUnits', () => {
  it('keeps the units without a position, by name', () => {
    const units = [
      unit('a', 'RTW 10', null),
      unit('b', 'ELW 1', somewhere),
      unit('c', 'RTW 2', null),
      unit('d', 'KTW 1', null),
    ];

    expect(unplacedUnits(units).map((u) => u.id)).toEqual(['d', 'c', 'a']);
  });

  it('is empty when every unit has a position', () => {
    expect(unplacedUnits([unit('a', 'RTW 1', somewhere)])).toEqual([]);
  });
});
