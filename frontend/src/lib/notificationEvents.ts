import type { UnitNotification } from '../api/types';

type Listener = (notification: UnitNotification) => void;

const listeners = new Set<Listener>();

/** Tells every listener (the snackbar) about a notification pushed over the
 * unit event stream. */
export function announceNotification(notification: UnitNotification): void {
  for (const listener of listeners) listener(notification);
}

/** Calls listener for every pushed notification; returns the unsubscribe
 * function. */
export function onNotification(listener: Listener): () => void {
  listeners.add(listener);
  return () => listeners.delete(listener);
}
