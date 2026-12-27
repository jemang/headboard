import { describe, expect, it } from 'vitest'
import { clearDrafts, DRAFT_LIFETIME_MS, draftSummary, loadDraft, saveDraft, type StoredDraft } from './policyDraftStore'

function memory() {
  const items = new Map<string, string>()

  return {
    items,
    getItem: (k: string) => items.get(k) ?? null,
    setItem: (k: string, v: string) => void items.set(k, v),
    removeItem: (k: string) => void items.delete(k),
    get length() {
      return items.size
    },
    key: (i: number) => [...items.keys()][i] ?? null,
  }
}

const NOW = 1_700_000_000_000

const draft: StoredDraft = {
  sha256: 'abc',
  pending: [{ op: 'remove', path: '/grants/1' }],
  rawDraft: null,
  note: 'why',
}

describe('policy draft store', () => {
  it('returns what was saved', () => {
    const store = memory()
    saveDraft(7, draft, store)

    expect(loadDraft(7, store)).toEqual(draft)
  })

  it('keeps one draft per account', () => {
    const store = memory()
    saveDraft(7, draft, store)

    expect(loadDraft(8, store)).toBeNull()
  })

  it('forgets the draft when nothing is staged', () => {
    const store = memory()
    saveDraft(7, draft, store)
    saveDraft(7, null, store)
    expect(store.items.size).toBe(0)

    saveDraft(7, draft, store)
    saveDraft(7, { ...draft, pending: [] }, store)
    expect(store.items.size).toBe(0)
  })

  it('keeps a raw edit with no staged operations', () => {
    const store = memory()
    saveDraft(7, { sha256: 'abc', pending: [], rawDraft: '{}', note: '' }, store)

    expect(loadDraft(7, store)?.rawDraft).toBe('{}')
  })

  it('ignores a stored value it cannot use', () => {
    const unusable = [
      'not json',
      '[]',
      `{"sha256":1,"pending":[],"savedAt":${NOW}}`,
      `{"sha256":"a","pending":{},"savedAt":${NOW}}`,
      `{"sha256":"a","pending":[],"rawDraft":null,"savedAt":${NOW}}`,
      '{"sha256":"a","pending":[{"op":"remove","path":"/grants/1"}],"rawDraft":null}',
    ]

    for (const raw of unusable) {
      const store = memory()
      store.setItem('headboard:policy-draft:7', raw)

      expect(loadDraft(7, store, NOW), raw).toBeNull()
      expect(store.items.size, raw).toBe(0)
    }
  })

  it('drops a draft once it is older than its lifetime', () => {
    const store = memory()
    saveDraft(7, draft, store, NOW)

    expect(loadDraft(7, store, NOW + DRAFT_LIFETIME_MS)).toEqual(draft)
    expect(loadDraft(7, store, NOW + DRAFT_LIFETIME_MS + 1)).toBeNull()
    expect(store.items.size).toBe(0)
  })

  it('forgets every draft on sign-out and leaves other keys alone', () => {
    const store = memory()
    saveDraft(7, draft, store)
    saveDraft(8, draft, store)
    store.setItem('headboard.signedIn', '1')

    clearDrafts(store)

    expect([...store.items.keys()]).toEqual(['headboard.signedIn'])
    expect(() => clearDrafts(undefined)).not.toThrow()
  })

  it('does nothing without an account or without storage', () => {
    const store = memory()
    saveDraft(undefined, draft, store)
    expect(store.items.size).toBe(0)
    expect(loadDraft(undefined, store)).toBeNull()
    expect(loadDraft(7, undefined)).toBeNull()
  })

  it('survives storage that throws', () => {
    const broken = {
      getItem: () => {
        throw new Error('blocked')
      },
      setItem: () => {
        throw new Error('full')
      },
      removeItem: () => {
        throw new Error('blocked')
      },
    }

    expect(loadDraft(7, broken)).toBeNull()
    expect(() => saveDraft(7, draft, broken)).not.toThrow()
  })

  it('names what was staged', () => {
    expect(draftSummary(draft)).toBe('1 change')
    expect(draftSummary({ pending: [draft.pending[0], draft.pending[0]], rawDraft: null })).toBe('2 changes')
    expect(draftSummary({ pending: [], rawDraft: '{}' })).toBe('a raw edit')
  })
})
