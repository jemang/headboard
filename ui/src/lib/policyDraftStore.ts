import type { PatchOp } from './api'

/**
 * What is staged in the policy editor and not saved yet. It is kept in this
 * browser so leaving the page, or a reload, does not drop the work.
 */
export interface StoredDraft {
  /** The policy revision the changes were staged on. */
  sha256: string
  pending: PatchOp[]
  rawDraft: string | null
  note: string
}

type DraftStorage = Pick<Storage, 'getItem' | 'setItem' | 'removeItem'>
type DraftKeys = Pick<Storage, 'length' | 'key' | 'removeItem'>

// A staged policy names hosts and rules, so it does not stay in the browser
// for long after the last time it was written.
export const DRAFT_LIFETIME_MS = 24 * 60 * 60 * 1000

const storage = (): Storage | undefined => {
  try {
    return globalThis.localStorage
  } catch {
    return undefined
  }
}

// One draft per account: a shared browser must not hand one person's staged
// policy to the next person who signs in.
const PREFIX = 'headboard:policy-draft:'
const key = (userId: number | string) => `${PREFIX}${userId}`

function parse(raw: string | null, now: number): StoredDraft | null {
  if (!raw) return null

  let value: unknown
  try {
    value = JSON.parse(raw)
  } catch {
    return null
  }

  if (typeof value !== 'object' || value === null) return null

  const { sha256, pending, rawDraft, note, savedAt } = value as Record<string, unknown>
  if (typeof sha256 !== 'string' || !Array.isArray(pending)) return null
  if (typeof savedAt !== 'number' || now - savedAt > DRAFT_LIFETIME_MS) return null
  if (rawDraft !== null && typeof rawDraft !== 'string') return null
  if (rawDraft === null && pending.length === 0) return null

  return { sha256, pending: pending as PatchOp[], rawDraft, note: typeof note === 'string' ? note : '' }
}

export function loadDraft(
  userId: number | string | undefined,
  store: DraftStorage | undefined = storage(),
  now = Date.now(),
): StoredDraft | null {
  if (userId === undefined) return null

  try {
    const raw = store?.getItem(key(userId)) ?? null
    const draft = parse(raw, now)
    // Expired or unusable: it is dropped, not left behind in the browser.
    if (raw !== null && draft === null) store?.removeItem(key(userId))

    return draft
  } catch {
    return null
  }
}

/** Keeps the draft, or forgets it when there is nothing staged. */
export function saveDraft(
  userId: number | string | undefined,
  draft: StoredDraft | null,
  store: DraftStorage | undefined = storage(),
  now = Date.now(),
) {
  if (userId === undefined) return

  try {
    if (draft === null || (draft.rawDraft === null && draft.pending.length === 0)) store?.removeItem(key(userId))
    else store?.setItem(key(userId), JSON.stringify({ ...draft, savedAt: now }))
  } catch {
    // Storage blocked or full: the editor still works, it just forgets.
  }
}

/**
 * Forgets every account's draft. Called on sign-out: whoever uses this browser
 * next must not find a staged policy in its storage.
 */
export function clearDrafts(store: DraftKeys | undefined = storage()) {
  if (!store) return

  try {
    const keys: string[] = []
    for (let i = 0; i < store.length; i++) {
      const k = store.key(i)
      if (k?.startsWith(PREFIX)) keys.push(k)
    }
    for (const k of keys) store.removeItem(k)
  } catch {
    // Storage blocked: nothing could have been kept there either.
  }
}

/** "2 changes" or "a raw edit", for the notice about a kept draft. */
export function draftSummary(draft: Pick<StoredDraft, 'pending' | 'rawDraft'>): string {
  if (draft.rawDraft !== null) return 'a raw edit'

  return `${draft.pending.length} change${draft.pending.length === 1 ? '' : 's'}`
}
