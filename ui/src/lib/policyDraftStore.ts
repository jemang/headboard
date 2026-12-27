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

const storage = (): DraftStorage | undefined => {
  try {
    return globalThis.localStorage
  } catch {
    return undefined
  }
}

// One draft per account: a shared browser must not hand one person's staged
// policy to the next person who signs in.
const key = (userId: number | string) => `headboard:policy-draft:${userId}`

function parse(raw: string | null): StoredDraft | null {
  if (!raw) return null

  let value: unknown
  try {
    value = JSON.parse(raw)
  } catch {
    return null
  }

  if (typeof value !== 'object' || value === null) return null

  const { sha256, pending, rawDraft, note } = value as Record<string, unknown>
  if (typeof sha256 !== 'string' || !Array.isArray(pending)) return null
  if (rawDraft !== null && typeof rawDraft !== 'string') return null
  if (rawDraft === null && pending.length === 0) return null

  return { sha256, pending: pending as PatchOp[], rawDraft, note: typeof note === 'string' ? note : '' }
}

export function loadDraft(userId: number | string | undefined, store: DraftStorage | undefined = storage()): StoredDraft | null {
  if (userId === undefined) return null

  try {
    return parse(store?.getItem(key(userId)) ?? null)
  } catch {
    return null
  }
}

/** Keeps the draft, or forgets it when there is nothing staged. */
export function saveDraft(
  userId: number | string | undefined,
  draft: StoredDraft | null,
  store: DraftStorage | undefined = storage(),
) {
  if (userId === undefined) return

  try {
    if (draft === null || (draft.rawDraft === null && draft.pending.length === 0)) store?.removeItem(key(userId))
    else store?.setItem(key(userId), JSON.stringify(draft))
  } catch {
    // Storage blocked or full: the editor still works, it just forgets.
  }
}

/** "2 changes" or "a raw edit", for the notice about a kept draft. */
export function draftSummary(draft: Pick<StoredDraft, 'pending' | 'rawDraft'>): string {
  if (draft.rawDraft !== null) return 'a raw edit'

  return `${draft.pending.length} change${draft.pending.length === 1 ? '' : 's'}`
}
