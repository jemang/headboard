/** One choice in a searchable select. */
export interface ComboOption {
  value: string
  label: string
  /** A second line under the label; searched too. */
  hint?: string
}

/**
 * The options a search leaves: every word typed must be somewhere in the
 * label or the hint, in any order and any case. An empty search keeps all.
 */
export function filterOptions(options: ComboOption[], query: string): ComboOption[] {
  const words = query.toLowerCase().split(/\s+/).filter(Boolean)
  if (words.length === 0) return options

  return options.filter((o) => {
    const text = `${o.label} ${o.hint ?? ''}`.toLowerCase()

    return words.every((w) => text.includes(w))
  })
}

/** The next highlighted row after an arrow key, wrapping at both ends. */
export function moveActive(at: number, step: 1 | -1, count: number): number {
  if (count === 0) return 0

  return (at + step + count) % count
}
