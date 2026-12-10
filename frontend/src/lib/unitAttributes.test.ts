import { describe, expect, it } from 'vitest';
import {
  attributeDraftErrors,
  attributeErrorMessages,
  attributesFromDrafts,
  newAttributeDraft,
  type AttributeDraft,
} from './unitAttributes';

const draft = (fields: Partial<AttributeDraft>): AttributeDraft => ({
  ...newAttributeDraft(),
  ...fields,
});

describe('attributeDraftErrors', () => {
  it('accepts valid values and ignores blank rows', () => {
    const drafts = [
      draft({ key: 'seats', type: 'number', text: '4,5' }),
      draft({ key: 'since', type: 'date', text: '2026-02-28' }),
      draft({ key: 'web', type: 'url', text: 'https://example.org' }),
      draft({}),
    ];
    expect(attributeDraftErrors(drafts)).toEqual([{}, {}, {}, {}]);
  });

  it('reports missing, duplicate and invalid keys', () => {
    const errors = attributeDraftErrors([
      draft({ text: 'value' }),
      draft({ key: 'Radio', text: 'a' }),
      draft({ key: 'radio', text: 'b' }),
      draft({ key: 'a\u0007', text: 'c' }),
    ]);
    expect(errors.map((e) => e.key)).toEqual([
      'keyRequired',
      'keyDuplicate',
      'keyDuplicate',
      'keyInvalid',
    ]);
  });

  it('reports values the server rejects', () => {
    const errors = attributeDraftErrors([
      draft({ key: 'n', type: 'number', text: 'four' }),
      draft({ key: 'd', type: 'date', text: '2026-02-30' }),
      draft({ key: 'u', type: 'url', text: 'ftp://example.org' }),
      draft({ key: 't', type: 'text', text: 'bell\u0007' }),
    ]);
    expect(errors.map((e) => e.value)).toEqual(['number', 'date', 'url', 'text']);
  });

  it('words every error', () => {
    for (const message of Object.values(attributeErrorMessages)) expect(message).toBeTruthy();
  });
});

describe('attributesFromDrafts', () => {
  it('converts the typed values and leaves out blank rows', () => {
    expect(
      attributesFromDrafts([
        draft({ key: ' seats ', type: 'number', text: '4,5' }),
        draft({ key: 'ready', type: 'boolean', flag: true }),
        draft({ key: 'since', type: 'date', text: ' 2026-01-02 ' }),
        draft({}),
      ]),
    ).toEqual([
      { key: 'seats', type: 'number', value: 4.5 },
      { key: 'ready', type: 'boolean', value: true },
      { key: 'since', type: 'date', value: '2026-01-02' },
    ]);
  });
});
