import { describe, expect, it } from 'vitest';
import { buildLabel } from './buildLabel';

const commit = 'abc1234def5678';

describe('buildLabel', () => {
  it('shows a release with its short commit', () => {
    expect(buildLabel('v1.2.3', commit)).toBe('v1.2.3 · abc1234');
  });

  it.each(['dev', '', '0.0.0', '(devel)', 'v0.0.0-20261217120000-abc1234def56'])(
    'shows only the short commit for the untagged version %j',
    (version) => {
      expect(buildLabel(version, commit)).toBe('abc1234');
    },
  );

  it.each(['', 'none', 'unknown'])('drops the unknown commit %j', (c) => {
    expect(buildLabel('v1.2.3', c)).toBe('v1.2.3');
    expect(buildLabel('dev', c)).toBe('');
  });

  it('handles missing fields', () => {
    expect(buildLabel()).toBe('');
    expect(buildLabel(undefined, commit)).toBe('abc1234');
  });
});
