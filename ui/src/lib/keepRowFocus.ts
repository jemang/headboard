import { useId, useLayoutEffect, useRef } from 'react'

/** The few DOM members the focus keeper needs, so tests can use plain objects. */
export interface FocusNode {
  isConnected: boolean
  focus(): void
  closest(selector: string): FocusNode | null
  getAttribute(name: string): string | null
  querySelector?(selector: string): FocusNode | null
}

export interface FocusScope {
  querySelectorAll(selector: string): Iterable<FocusNode> | ArrayLike<FocusNode>
  querySelector(selector: string): FocusNode | null
}

/** The row that had focus before a commit, and the group it sat in. */
export interface FocusedRow {
  key: string
  group: string | null
}

/**
 * The row of this board that has focus right now, read while rendering, when
 * the page still shows the previous commit. No focus or blur events: Chrome
 * does not fire them while the window is in the background, and removing a
 * focused node fires none at all.
 */
export function focusedRow(active: FocusNode | null, scope: string): FocusedRow | null {
  const row = active?.closest('[data-row-key]')
  if (!row || row.closest('[data-focus-scope]')?.getAttribute('data-focus-scope') !== scope) return null

  const key = row.getAttribute('data-row-key')
  if (key === null) return null

  return { key, group: row.closest('[data-group]')?.getAttribute('data-group') ?? null }
}

/**
 * After a commit: when the row that had focus was unmounted (a live update
 * moved it to the other group, which re-parents it) and focus fell to the
 * page, focus the same row in its new place. If the row is gone (deleted,
 * filtered out), focus the header of the group it was in, or the first
 * header if that group is gone too. Focus the person put anywhere else is
 * left alone.
 */
export function restoreRowFocus(box: FocusScope, before: FocusedRow | null, active: FocusNode | null, body: unknown): 'row' | 'group-header' | 'header' | 'none' {
  if (before === null) return 'none'
  if (active && active !== body && active.isConnected) return 'none'

  const row = Array.from(box.querySelectorAll('[data-row-key]')).find((r) => r.getAttribute('data-row-key') === before.key)
  if (row) {
    // The row's own open button holds focus; the row itself is not focusable.
    ;(row.querySelector?.('[data-row-open]') ?? row).focus()

    return 'row'
  }

  const group = before.group === null
    ? undefined
    : Array.from(box.querySelectorAll('[data-group]')).find((g) => g.getAttribute('data-group') === before.group)
  const own = group && Array.from(box.querySelectorAll('[data-group-header]')).find((h) => h.closest('[data-group]') === group)
  if (own) {
    own.focus()

    return 'group-header'
  }

  const first = box.querySelector('[data-group-header]')
  first?.focus()

  return first ? 'header' : 'none'
}

/**
 * Keeps keyboard focus on a device row when a live update moves it between
 * the Online and Offline groups. Spread the returned props on the board's
 * container; rows carry data-row-key, group headers data-group-header and
 * tabIndex -1.
 */
export function useKeepRowFocus() {
  const scope = useId()
  const box = useRef<HTMLDivElement>(null)
  const active = () => document.activeElement as HTMLElement | null
  const before = typeof document === 'undefined' ? null : focusedRow(active(), scope)

  useLayoutEffect(() => {
    // Rows and headers are HTMLElements, which all have focus().
    if (box.current) restoreRowFocus(box.current as unknown as FocusScope, before, active(), document.body)
  })

  return { ref: box, 'data-focus-scope': scope }
}
