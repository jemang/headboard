import { useEffect, useRef, type KeyboardEvent } from 'react'
import { useScrollCue } from '../lib/scrollCue'
import { cn } from '../lib/cn'

/**
 * Scrolls sideways when it does not fit, and keeps the active tab in view.
 * Keyboard: one tab stop for the strip; arrow keys, Home and End move between
 * tabs. With `idBase`, each tab names its panel (`<idBase>-panel-<id>`) so the
 * panels can be labelled by their tab (`<idBase>-tab-<id>`). With
 * `panels="active"` only the selected tab points at a panel, for pages that
 * render just the one: the other panels are then rendered here as hidden,
 * empty placeholders, so every tab still points at a panel that exists.
 */
export function Tabs<T extends string>({
  items,
  value,
  onChange,
  label,
  idBase,
  panels = 'all',
}: {
  items: readonly { id: T; label: string }[]
  value: T
  onChange: (id: T) => void
  label: string
  idBase?: string
  /** 'active' when only the selected tab's panel is rendered: only that tab then names a panel. */
  panels?: 'all' | 'active'
}) {
  const active = useRef<HTMLButtonElement>(null)
  const strip = useRef<HTMLDivElement>(null)
  // Fade each edge while more tabs sit past it.
  const cue = useScrollCue(strip)

  useEffect(() => {
    // Scroll the strip sideways only: scrollIntoView would also scroll the
    // page, which on a phone pushed the header under the sticky top bar.
    const el = active.current
    const box = strip.current
    if (!el || !box) return
    const a = el.getBoundingClientRect()
    const b = box.getBoundingClientRect()
    if (a.left < b.left) box.scrollLeft -= b.left - a.left
    else if (a.right > b.right) box.scrollLeft += a.right - b.right
  }, [value])

  const move = (e: KeyboardEvent<HTMLDivElement>) => {
    const at = items.findIndex((t) => t.id === value)
    const to =
      e.key === 'ArrowRight' ? (at + 1) % items.length
      : e.key === 'ArrowLeft' ? (at - 1 + items.length) % items.length
      : e.key === 'Home' ? 0
      : e.key === 'End' ? items.length - 1
      : -1
    if (to < 0 || to === at) return

    e.preventDefault()
    onChange(items[to].id)
    // focus follows the selection; the buttons are the same elements after the re-render
    strip.current?.querySelectorAll<HTMLButtonElement>('[role="tab"]')[to]?.focus()
  }

  return (
    <>
    <div
      ref={strip}
      onKeyDown={move}
      role="tablist"
      aria-label={label}
      className={cn(
        'flex gap-1 overflow-x-auto border-b border-border [scrollbar-width:none] [&::-webkit-scrollbar]:hidden',
        cue,
      )}
    >
      {items.map((t) => (
        <button
          key={t.id}
          ref={t.id === value ? active : undefined}
          type="button"
          role="tab"
          id={idBase ? `${idBase}-tab-${t.id}` : undefined}
          aria-controls={idBase ? `${idBase}-panel-${t.id}` : undefined}
          aria-selected={t.id === value}
          tabIndex={t.id === value ? 0 : -1}
          onClick={() => onChange(t.id)}
          className={cn(
            'min-h-11 shrink-0 whitespace-nowrap border-b-2 px-3 text-sm transition-colors md:min-h-0 md:py-2',
            t.id === value ? 'border-accent-500 font-semibold text-foreground' : 'border-transparent text-muted-foreground hover:text-foreground',
          )}
        >
          {t.label}
        </button>
      ))}
    </div>
    {/* With panels="active" the page renders only the selected panel. Every
        tab still names a panel, so the others exist here, hidden and empty,
        each with the same stable id; the page mounts the content when that
        tab is chosen (and stops rendering this placeholder for it). */}
    {idBase && panels === 'active' &&
      items
        .filter((t) => t.id !== value)
        .map((t) => <div key={t.id} role="tabpanel" id={`${idBase}-panel-${t.id}`} aria-labelledby={`${idBase}-tab-${t.id}`} hidden />)}
    </>
  )
}
