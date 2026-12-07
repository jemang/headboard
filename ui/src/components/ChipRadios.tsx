import { useEffect, useRef, type KeyboardEvent, type ReactNode } from 'react'
import { cn } from '../lib/cn'
import { useScrollCue } from '../lib/scrollCue'

/**
 * A row of filter chips that behaves as a radio group: one tab stop (the
 * checked chip), arrow keys move and select, Home and End jump to the ends.
 * Scrolls sideways on a phone.
 */
export function ChipRadios<T extends string>({
  items,
  value,
  onChange,
  label = 'Show',
}: {
  items: readonly { id: T; label: ReactNode }[]
  value: T
  onChange: (id: T) => void
  label?: string
}) {
  const group = useRef<HTMLDivElement>(null)
  // On a phone the row scrolls: fade the edges that hide more chips.
  const cue = useScrollCue(group)

  // A link can open the page on a chip far along the row (the dashboard's
  // tiles do): scroll the row, not the page, so the chosen chip is in view.
  useEffect(() => {
    const row = group.current
    const chip = row?.querySelector<HTMLElement>('[aria-checked="true"]')
    if (!row || !chip || row.scrollWidth <= row.clientWidth) return
    const r = row.getBoundingClientRect()
    const c = chip.getBoundingClientRect()
    if (c.left < r.left || c.right > r.right) {
      row.scrollLeft += c.left - r.left - (r.width - c.width) / 2
    }
  }, [value])

  const move = (e: KeyboardEvent<HTMLDivElement>) => {
    const at = Math.max(0, items.findIndex((i) => i.id === value))
    const last = items.length - 1
    const to =
      e.key === 'ArrowRight' || e.key === 'ArrowDown' ? (at === last ? 0 : at + 1)
      : e.key === 'ArrowLeft' || e.key === 'ArrowUp' ? (at === 0 ? last : at - 1)
      : e.key === 'Home' ? 0
      : e.key === 'End' ? last
      : -1
    if (to < 0) return

    e.preventDefault()
    if (to !== at) onChange(items[to].id)
    group.current?.querySelectorAll<HTMLButtonElement>('[role="radio"]')[to]?.focus()
  }

  return (
    <div
      ref={group}
      role="radiogroup"
      aria-label={label}
      onKeyDown={move}
      className={cn(
        '-mx-4 flex gap-2 overflow-x-auto px-4 [scrollbar-width:none] md:mx-0 md:flex-wrap md:overflow-visible md:px-0 md:[mask-image:none] [&::-webkit-scrollbar]:hidden',
        cue,
      )}
    >
      {items.map((c) => {
        const checked = c.id === value

        return (
          <button
            key={c.id || 'all'}
            type="button"
            role="radio"
            aria-checked={checked}
            tabIndex={checked ? 0 : -1}
            onClick={() => onChange(c.id)}
            className={cn(
              'inline-flex h-10 shrink-0 items-center gap-1.5 whitespace-nowrap rounded-full border px-3 text-sm transition-colors md:h-9',
              checked
                ? 'border-accent-500/50 bg-accent-500/15 font-medium text-accent-700 dark:text-accent-400'
                : 'border-border text-muted-foreground hover:text-foreground',
            )}
          >
            {c.label}
          </button>
        )
      })}
    </div>
  )
}
