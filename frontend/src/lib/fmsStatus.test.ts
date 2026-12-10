import { describe, expect, it } from 'vitest';
import { fmsStatusCodes, fmsStatusColor, fmsStatusLabels } from './fmsStatus';

describe('fmsStatus', () => {
  it('labels every code', () => {
    for (const code of fmsStatusCodes) expect(fmsStatusLabels[code]).toBeTruthy();
  });

  it.each([
    [1, 'success'],
    [2, 'success'],
    [3, 'warning'],
    [8, 'warning'],
    [5, 'error'],
    [0, 'error'],
    [6, 'default'],
    [9, 'info'],
  ] as const)('colors status %i %s', (code, color) => {
    expect(fmsStatusColor(code)).toBe(color);
  });
});
