import { useEffect, useId, useRef, useState, type ReactNode } from 'react'
import { Info } from 'lucide-react'
import { cn } from '../lib/cn'

const HALF = 136 // half the bubble's width (w-68), for keeping it on screen
const GAP = 6

/**
 * A small explanation that stays out of the way until asked for. It opens on
 * hover and keyboard focus, and on tap, since a phone has no hover; Escape, a
 * second tap or a tap elsewhere closes it. The bubble is position: fixed, so a
 * scrolling table or a sheet cannot clip it, and it stays inside the window:
 * below the trigger, or above it near the bottom edge.
 */
export function Tip({
  content,
  label,
  className,
  children,
}: {
  /** What the bubble says. */
  content: ReactNode
  /** The trigger's accessible name, e.g. "About session lifetime". */
  label: string
  className?: string
  /** The trigger's face; an info icon when left out. */
  children?: ReactNode
}) {
  const [at, setAt] = useState<{ x: number; y: number; above: boolean } | null>(null)
  const pinned = useRef(false)
  const ref = useRef<HTMLButtonElement>(null)
  const id = useId()

  const open = () => {
    const r = ref.current?.getBoundingClientRect()
    if (!r) return
    const above = r.bottom + 160 > window.innerHeight
    setAt({
      x: Math.min(Math.max(r.left + r.width / 2, HALF + 8), window.innerWidth - HALF - 8),
      y: above ? r.top - GAP : r.bottom + GAP,
      above,
    })
  }
  const close = () => {
    pinned.current = false
    setAt(null)
  }

  useEffect(() => {
    if (!at) return
    const onKey = (e: KeyboardEvent) => e.key === 'Escape' && close()
    const onDown = (e: PointerEvent) => {
      if (!ref.current?.contains(e.target as Node)) close()
    }
    // A scroll moves the trigger away from a fixed bubble.
    window.addEventListener('keydown', onKey)
    window.addEventListener('pointerdown', onDown)
    window.addEventListener('scroll', close, true)

    return () => {
      window.removeEventListener('keydown', onKey)
      window.removeEventListener('pointerdown', onDown)
      window.removeEventListener('scroll', close, true)
    }
  }, [at])

  return (
    <button
      ref={ref}
      type="button"
      aria-label={label}
      aria-describedby={at ? id : undefined}
      aria-expanded={at !== null}
      onMouseEnter={open}
      onMouseLeave={() => !pinned.current && setAt(null)}
      onFocus={open}
      onBlur={close}
      onClick={(e) => {
        // Inside a clickable row the tap is for the tip, not the row.
        e.stopPropagation()
        if (pinned.current) return close()
        pinned.current = true
        open()
      }}
      onKeyDown={(e) => e.stopPropagation()}
      className={cn(
        // The icon is 16px; the padding gives it a 44px target on a phone.
        '-m-2 inline-flex shrink-0 items-center justify-center rounded-md p-2 align-middle text-muted-foreground transition-colors hover:text-foreground max-md:-m-3.5 max-md:p-3.5',
        'focus-visible:outline-2 focus-visible:outline-offset-[-4px] focus-visible:outline-accent-500',
        className,
      )}
    >
      {children ?? <Info aria-hidden className="size-4" strokeWidth={1.75} />}
      {at && (
        <span
          id={id}
          role="tooltip"
          style={{ left: at.x, top: at.y }}
          className={cn(
            'pointer-events-none fixed z-50 w-68 -translate-x-1/2 rounded-md border border-border bg-surface-1 px-3 py-2 text-left text-xs font-normal leading-relaxed whitespace-normal text-foreground shadow-card',
            at.above && '-translate-y-full',
          )}
        >
          {content}
        </span>
      )}
    </button>
  )
}
