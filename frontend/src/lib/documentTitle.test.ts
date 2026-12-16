import { describe, expect, it } from 'vitest';
import { documentTitle } from './documentTitle';

describe('documentTitle', () => {
  it.each([
    ['/', 'Home - Units - TMD'],
    ['/units', 'Units - Units - TMD'],
    ['/audit-log/', 'Audit log - Units - TMD'],
    ['/callback', 'Login - Units - TMD'],
    ['/unknown', 'Units - TMD'],
  ])('titles %s', (path, title) => {
    expect(documentTitle(path)).toBe(title);
  });
});
