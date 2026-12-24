import { describe, expect, it } from 'vitest';
import type { NotificationKind, UnitNotification } from '../api/types';
import { changedText, missionPlace, nextAnnounced } from './notifications';

let ids = 0;

function notification(
  kind: NotificationKind,
  referenceId: string | null,
  fields: Partial<UnitNotification> = {},
): UnitNotification {
  ids += 1;
  return {
    id: `n${ids}`,
    unitId: 'u1',
    kind,
    lat: null,
    lon: null,
    title: null,
    address: null,
    details: null,
    referenceId,
    changed: [],
    timestamp: '2026-12-24T10:00:00Z',
    createdAt: '2026-12-24T10:00:00Z',
    updatedAt: '2026-12-24T10:00:00Z',
    createdBy: null,
    updatedBy: null,
    ...fields,
  };
}

const alarm = (ref: string | null, lat = 50) => notification('alarm', ref, { lat, lon: 7 });

describe('changedText', () => {
  it('lists the changed fields of an update only', () => {
    const update = notification('mission_update', 'E-1', { changed: ['address', 'type'] });
    expect(changedText(update)).toBe('Changed: address, type');
    expect(changedText(alarm('E-1'))).toBeNull();
  });
});

describe('nextAnnounced', () => {
  it('keeps an unread alarm unless its own mission has news', () => {
    const shown = alarm('E-1');
    const ownAbort = notification('mission_abort', 'E-1');
    const otherUpdate = notification('mission_update', 'E-2');
    const otherUnit = notification('mission_abort', 'E-1', { unitId: 'u2' });
    const otherAlarm = alarm('E-2');
    expect(nextAnnounced(shown, ownAbort)).toBe(ownAbort);
    expect(nextAnnounced(shown, otherUpdate)).toBe(shown);
    expect(nextAnnounced(shown, otherUnit)).toBe(shown);
    expect(nextAnnounced(shown, otherAlarm)).toBe(otherAlarm);
  });

  it('shows the newest otherwise', () => {
    const update = notification('mission_update', 'E-1');
    expect(nextAnnounced(null, update)).toBe(update);
    const abort = notification('mission_abort', 'E-2');
    expect(nextAnnounced(update, abort)).toBe(abort);
  });
});

describe('missionPlace', () => {
  it('is null without notifications', () => {
    expect(missionPlace([])).toBeNull();
  });

  it('takes the position of the latest update that has one', () => {
    const moved = notification('mission_update', 'E-1', { lat: 51, lon: 8 });
    const renamed = notification('mission_update', 'E-1');
    expect(missionPlace([renamed, moved, alarm('E-1')])).toEqual({
      lat: 51,
      lon: 8,
      latest: renamed,
    });
  });

  it('does not take the position of another mission', () => {
    expect(missionPlace([notification('mission_update', 'E-2'), alarm('E-1')])).toBeNull();
  });

  it('is null once the mission is aborted, without falling back to an older one', () => {
    expect(
      missionPlace([notification('mission_abort', 'E-2'), alarm('E-2'), alarm('E-1')]),
    ).toBeNull();
  });

  it('stays when another mission is aborted', () => {
    const current = alarm('E-2', 52);
    expect(
      missionPlace([notification('mission_abort', 'E-1'), current, alarm('E-1')])?.latest,
    ).toBe(current);
  });

  it('comes back when the unit is alarmed again after the abort', () => {
    const again = alarm('E-1');
    expect(missionPlace([again, notification('mission_abort', 'E-1')])?.latest).toBe(again);
  });
});
