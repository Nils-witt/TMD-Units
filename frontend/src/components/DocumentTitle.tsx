import { useEffect } from 'react';
import { useLocation } from 'react-router';
import { documentTitle } from '../lib/documentTitle';

/** Keeps the browser tab title in sync with the current page. */
export default function DocumentTitle() {
  const { pathname } = useLocation();
  useEffect(() => {
    document.title = documentTitle(pathname);
  }, [pathname]);
  return null;
}
