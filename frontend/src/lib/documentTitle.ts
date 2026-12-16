import { ROUTES } from '../routes';

// The tab title is "<page> - <application> - TMD" in every TMD UI, so tabs of
// the different services can be told apart.
const APPLICATION = 'Units';

const PAGE_NAMES: Readonly<Record<string, string>> = {
  [ROUTES.home]: 'Home',
  [ROUTES.login]: 'Login',
  [ROUTES.callback]: 'Login',
  [ROUTES.units]: 'Units',
  [ROUTES.map]: 'Map',
  [ROUTES.users]: 'Users',
  [ROUTES.groups]: 'Groups',
  [ROUTES.auditLog]: 'Audit log',
  [ROUTES.settings]: 'Settings',
  [ROUTES.sync]: 'Sync',
};

/** documentTitle is the browser tab title for a path; a path without a page
 * of its own gets "Units - TMD". */
export function documentTitle(pathname: string): string {
  const path = pathname.length > 1 ? pathname.replace(/\/+$/, '') : pathname;
  return [PAGE_NAMES[path], APPLICATION, 'TMD'].filter(Boolean).join(' - ');
}
