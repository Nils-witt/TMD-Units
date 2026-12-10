import { describe, expect, it } from 'vitest';
import { fmtDate, fmtSpeed } from './format';

describe('fmtDate', () => {
  it('passes through what is not a date', () => {
    expect(fmtDate('soon')).toBe('soon');
  });

  it('formats a timestamp with date and time', () => {
    expect(fmtDate('2026-12-10T12:00:00Z')).toMatch(/2026/);
  });
});

describe('fmtSpeed', () => {
  it('converts m/s to km/h with one decimal', () => {
    expect(fmtSpeed(10)).toBe('36.0');
  });
});
