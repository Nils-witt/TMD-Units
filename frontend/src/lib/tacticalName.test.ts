import { describe, expect, it } from 'vitest';
import { cleanTacticalName, formatTacticalName } from './tacticalName';

describe('formatTacticalName', () => {
  it('formats a full call sign as it is spoken', () => {
    expect(
      formatTacticalName({
        organisation: 'Rotkreuz',
        regionalAssociation: 'Musterstadt',
        localAssociation: '12',
        function: '83',
        number: '1',
      }),
    ).toBe('Rotkreuz Musterstadt 12/83-1');
  });

  it('leaves out the separators next to missing parts', () => {
    expect(formatTacticalName({ organisation: 'Rotkreuz', function: '83' })).toBe('Rotkreuz 83');
    expect(formatTacticalName({ localAssociation: '12', number: '1' })).toBe('12-1');
  });

  it('is empty without a name', () => {
    expect(formatTacticalName(null)).toBe('');
  });
});

describe('cleanTacticalName', () => {
  it('trims the parts and drops empty ones', () => {
    expect(cleanTacticalName({ organisation: ' Rotkreuz ', number: '  ' })).toEqual({
      organisation: 'Rotkreuz',
    });
  });

  it('is null when no part is left', () => {
    expect(cleanTacticalName({ function: ' ' })).toBeNull();
  });
});
