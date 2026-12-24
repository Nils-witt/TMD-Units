import type { NotificationField, NotificationKind, UnitNotification } from '../api/types';

export const notificationKindLabels: Record<NotificationKind, string> = {
  alarm: 'Alarm',
  mission_update: 'Mission Update',
  mission_abort: 'Mission Abort',
};

const fieldLabels: Record<NotificationField, string> = {
  type: 'type',
  address: 'address',
  position: 'position',
  details: 'details',
};

/** What an update changed as text, or null for the other kinds. */
export function changedText(n: UnitNotification): string | null {
  return n.changed.length === 0
    ? null
    : `Changed: ${n.changed.map((f) => fieldLabels[f]).join(', ')}`;
}

/** Whether a and b tell the same unit about the same mission. */
function sameMission(a: UnitNotification, b: UnitNotification): boolean {
  if (a.id === b.id) return true;
  return a.unitId === b.unitId && a.referenceId !== null && a.referenceId === b.referenceId;
}

/** The notification to announce when incoming arrives while shown is still
 * open: the newer one, but an unread alarm gives way only to another alarm or
 * to news of its own mission. */
export function nextAnnounced(
  shown: UnitNotification | null,
  incoming: UnitNotification,
): UnitNotification {
  if (shown?.kind !== 'alarm' || incoming.kind === 'alarm') return incoming;
  return sameMission(shown, incoming) ? incoming : shown;
}

export interface MissionPlace {
  lat: number;
  lon: number;
  /** The mission's latest alarm or update, which describes it. */
  latest: UnitNotification;
}

/** Where the unit's newest mission is, from its notifications, newest first.
 * Null once that mission is aborted, or while its place is unknown. */
export function missionPlace(notifications: UnitNotification[]): MissionPlace | null {
  const at = notifications.findIndex((n) => n.kind !== 'mission_abort');
  const latest = notifications[at];
  if (!latest) return null;
  if (notifications.slice(0, at).some((n) => sameMission(n, latest))) return null;
  // An update may come without a position; an earlier one still holds then.
  for (const n of notifications.slice(at)) {
    if (n.lat !== null && n.lon !== null && n.kind !== 'mission_abort' && sameMission(n, latest)) {
      return { lat: n.lat, lon: n.lon, latest };
    }
  }
  return null;
}
