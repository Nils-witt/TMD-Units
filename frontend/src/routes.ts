// The Go server serves the app at the root. The router is declared from these
// segments (App.tsx) and every link and redirect uses the paths built from
// them, so a path can't drift between the two.
export const ROUTE_SEGMENTS = {
  login: 'login',
  callback: 'callback',
  users: 'users',
  groups: 'groups',
  auditLog: 'audit-log',
  settings: 'settings',
  sync: 'sync',
  units: 'units',
  map: 'map',
} as const;

export const ROUTES = {
  home: '/',
  login: `/${ROUTE_SEGMENTS.login}`,
  callback: `/${ROUTE_SEGMENTS.callback}`,
  users: `/${ROUTE_SEGMENTS.users}`,
  groups: `/${ROUTE_SEGMENTS.groups}`,
  auditLog: `/${ROUTE_SEGMENTS.auditLog}`,
  settings: `/${ROUTE_SEGMENTS.settings}`,
  sync: `/${ROUTE_SEGMENTS.sync}`,
  units: `/${ROUTE_SEGMENTS.units}`,
  map: `/${ROUTE_SEGMENTS.map}`,
} as const;
