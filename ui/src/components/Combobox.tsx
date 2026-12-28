import { useEffect, useId, useRef, useState } from 'react'
import { createPortal } from 'react-dom'
import { Check, ChevronDown, Search } from 'lucide-react'
import { cn } from '../lib/cn'
import { filterOptions, moveActive, type ComboOption } from '../lib/combobox'
import { MD, useMediaQuery } from '../lib/useMediaQuery'

/**
 * A select for a list too long to scroll through: people, users, devices. It
 * looks like the plain select until it is opened; then it has a search box and
 * a list that is filtered while typing.
 *
 * The list is portaled and fixed, like the action menu, so a drawer or a
 * dialog cannot clip it. On a phone it opens at the top of the screen, where
 * the keyboard does not cover it. Arrow keys move, Enter picks, Escape and Tab
 * close; a press outside closes too.
 */
export function Combobox({
  value,
  onChange,
  options,
  className,
  disabled,
  invalid,
  searchPlaceholder = 'Search',
  'aria-label': ariaLabel,
  'aria-describedby': describedBy,
}: {
  value: string | number
  onChange: (v: string) => void
  options: ComboOption[]
  className?: string
  disabled?: boolean
  invalid?: boolean
  searchPlaceholder?: string
  'aria-label'?: string
  'aria-describedby'?: string
}) {
  const [pos, setPos] = useState<React.CSSProperties | null>(null)
  const [query, setQuery] = useState('')
  const [active, setActive] = useState(0)
  const open = pos !== null
  const wide = useMediaQuery(MD)
  const trigger = useRef<HTMLButtonElement>(null)
  const panel = useRef<HTMLDivElement>(null)
  const listId = useId()

  const chosen = options.find((o) => o.value === String(value))
  const shown = filterOptions(options, query)

  const close = (refocus = true) => {
    setPos(null)
    if (refocus) trigger.current?.focus()
  }

  const pick = (o: ComboOption) => {
    close()
    if (o.value !== String(value)) onChange(o.value)
  }

  const toggle = () => {
    if (open || !trigger.current) return close(false)

    setQuery('')
    setActive(Math.max(0, options.findIndex((o) => o.value === String(value))))

    if (!wide) {
      // Above the keyboard, whatever the control's own place on the screen.
      setPos({ top: 8, left: 8, right: 8 })

      return
    }

    const r = trigger.current.getBoundingClientRect()
    const below = window.innerHeight - r.bottom
    const up = below < 320 && r.top > below
    const width = Math.max(r.width, 256)

    setPos({
      ...(up ? { bottom: window.innerHeight - r.top + 4 } : { top: r.bottom + 4 }),
      left: Math.max(8, Math.min(r.left, window.innerWidth - width - 8)),
      width,
    })
  }

  useEffect(() => {
    if (!open) return

    const onDown = (e: PointerEvent) => {
      const t = e.target as Node
      if (!panel.current?.contains(t) && !trigger.current?.contains(t)) setPos(null)
    }
    // A scroll of the page moves the control away from its list. The list's
    // own scroll does not, and neither does the keyboard opening on a phone.
    const onScroll = (e: Event) => {
      if (!panel.current?.contains(e.target as Node)) setPos(null)
    }

    document.addEventListener('pointerdown', onDown)
    if (wide) window.addEventListener('scroll', onScroll, true)

    return () => {
      document.removeEventListener('pointerdown', onDown)
      window.removeEventListener('scroll', onScroll, true)
    }
  }, [open, wide])

  useEffect(() => {
    if (open) panel.current?.querySelector('[data-active="true"]')?.scrollIntoView({ block: 'nearest' })
  }, [open, active, query])

  const onKeyDown = (e: React.KeyboardEvent) => {
    if (e.key === 'Escape' || e.key === 'Tab') {
      e.preventDefault()
      e.stopPropagation()
      close()
    } else if (e.key === 'ArrowDown' || e.key === 'ArrowUp') {
      e.preventDefault()
      setActive((at) => moveActive(Math.min(at, Math.max(shown.length - 1, 0)), e.key === 'ArrowDown' ? 1 : -1, shown.length))
    } else if (e.key === 'Home' || e.key === 'End') {
      e.preventDefault()
      setActive(e.key === 'Home' ? 0 : Math.max(shown.length - 1, 0))
    } else if (e.key === 'Enter') {
      e.preventDefault()
      e.stopPropagation()
      const o = shown[Math.min(active, shown.length - 1)]
      if (o) pick(o)
    }
  }

  const at = Math.min(active, Math.max(shown.length - 1, 0))

  return (
    <span className={cn('relative inline-flex min-w-0 max-w-full', className)}>
      <button
        ref={trigger}
        type="button"
        aria-label={ariaLabel ? `${ariaLabel}: ${chosen ? chosen.label : String(value)}` : undefined}
        aria-describedby={describedBy}
        aria-haspopup="listbox"
        aria-expanded={open}
        aria-invalid={invalid || undefined}
        disabled={disabled}
        onClick={toggle}
        className={cn(
          'h-11 w-full min-w-0 truncate rounded-lg border border-border bg-surface-1 pl-3 pr-9 text-left text-sm md:h-9',
          'transition-colors hover:border-accent-500/40 focus:border-accent-500 focus:outline-none',
          'disabled:cursor-not-allowed disabled:text-muted-foreground disabled:hover:border-border',
          open && 'border-accent-500',
          invalid && 'border-danger focus:border-danger',
        )}
      >
        {chosen ? chosen.label : String(value)}
      </button>
      <ChevronDown aria-hidden className={cn('pointer-events-none absolute right-2.5 top-1/2 size-4 -translate-y-1/2 text-muted-foreground', disabled && 'opacity-40')} strokeWidth={1.5} />

      {open && createPortal(
        <div
          ref={panel}
          style={pos}
          className="fixed z-[60] flex max-h-[min(22rem,calc(100dvh-1rem))] flex-col overflow-hidden rounded-lg border border-border bg-surface-0 shadow-raised animate-rise"
        >
          <div className="relative shrink-0 border-b border-border">
            <Search aria-hidden className="pointer-events-none absolute left-3 top-1/2 size-4 -translate-y-1/2 text-muted-foreground" strokeWidth={1.5} />
            <input
              autoFocus
              role="combobox"
              aria-label={ariaLabel ? `Search: ${ariaLabel}` : 'Search'}
              aria-expanded
              aria-controls={listId}
              aria-activedescendant={shown.length > 0 ? `${listId}-${at}` : undefined}
              aria-autocomplete="list"
              value={query}
              onChange={(e) => {
                setQuery(e.target.value)
                setActive(0)
              }}
              onKeyDown={onKeyDown}
              placeholder={searchPlaceholder}
              className="bare h-11 w-full bg-transparent pl-9 pr-3 text-sm outline-none md:h-10"
            />
          </div>

          <ul id={listId} role="listbox" aria-label={ariaLabel} className="min-h-0 flex-1 overflow-y-auto p-1">
            {shown.map((o, i) => (
              <li
                key={o.value}
                id={`${listId}-${i}`}
                role="option"
                aria-selected={o.value === String(value)}
                data-active={i === at}
                // Kept from taking focus, so typing goes on in the search box.
                onPointerDown={(e) => e.preventDefault()}
                onPointerMove={() => setActive(i)}
                onClick={() => pick(o)}
                className={cn(
                  'flex min-h-11 cursor-pointer items-center gap-2 rounded-md px-3 py-1.5 text-sm md:min-h-9',
                  i === at && 'bg-surface-2',
                )}
              >
                <span className="min-w-0 flex-1">
                  <span className="block break-words">{o.label}</span>
                  {o.hint && <span className="block text-xs text-muted-foreground">{o.hint}</span>}
                </span>
                {o.value === String(value) && <Check aria-hidden className="size-4 shrink-0 text-accent-700 dark:text-accent-400" strokeWidth={1.75} />}
              </li>
            ))}
            {shown.length === 0 && <li role="presentation" className="px-3 py-3 text-sm text-muted-foreground">Nothing matches “{query.trim()}”.</li>}
          </ul>
        </div>,
        document.body,
      )}
    </span>
  )
}
