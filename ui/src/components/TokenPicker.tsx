import { TriangleAlert, X } from 'lucide-react'
import { useEffect, useId, useLayoutEffect, useMemo, useRef, useState } from 'react'
import { createPortal } from 'react-dom'
import { clsx } from 'clsx'
import type { Tokens } from '../lib/api'
import { validateToken, type Slot } from '../lib/tokenValidation'
import { CHIP_REMOVE } from './chipRemove'

/**
 * The token picker is the difference between a form and a textarea.
 *
 * Every suggestion comes from the live tailnet: real usernames, groups defined
 * above in this document, tags that actually have an owner, hosts, plus the
 * autogroups the policy language defines. Anything typed that is not one of
 * those is flagged before save rather than after — which is the failure mode
 * raw editor has.
 */

const SLOT_LABEL: Record<Slot, string> = {
  src: 'Add a source',
  'acl-dst': 'Add a destination',
  'grant-dst': 'Add a destination',
  via: 'Add a via tag',
  ip: 'Add a port or protocol',
}

export function TokenPicker({
  values,
  onChange,
  tokens,
  slot,
  placeholder,
  label,
}: {
  values: string[]
  onChange: (next: string[]) => void
  tokens: Tokens
  slot: Slot
  placeholder?: string
  /** Accessible name of the text box; the visible caption next to it is not tied to it. */
  label?: string
}) {
  const [draft, setDraft] = useState('')
  const [open, setOpen] = useState(false)
  // The suggestion the arrow keys are on; -1 until one is pressed.
  const [active, setActive] = useState(-1)
  const [pos, setPos] = useState<React.CSSProperties | null>(null)
  const inputRef = useRef<HTMLInputElement>(null)
  const box = useRef<HTMLDivElement>(null)
  const listId = useId()

  const suggestions = useMemo(() => {
    if (slot === 'ip') return []

    const all = slot === 'via'
      ? tokens.tags
      : [
          ...tokens.users,
          ...tokens.groups,
          ...tokens.tags,
          ...tokens.hosts,
          ...tokens.autogroups,
        ]

    const q = draft.toLowerCase()

    return all.filter((t) => t.toLowerCase().includes(q) && !values.includes(t)).slice(0, 8)
  }, [draft, slot, tokens, values])

  const add = (token: string) => {
    const t = token.trim()

    if (t === '') return

    onChange([...values, t])
    setDraft('')
    setOpen(false)
    setActive(-1)
    inputRef.current?.focus()
  }
  const pick = (s: string) => add(slot === 'acl-dst' && !s.startsWith('autogroup:') ? `${s}:` : s)
  const listOpen = open && suggestions.length > 0

  // The list is portaled and fixed under the field (above it when there is no
  // room below), so a dialog's or table's overflow cannot clip it.
  useLayoutEffect(() => {
    if (!listOpen) return

    const place = () => {
      const r = box.current?.getBoundingClientRect()
      if (!r) return
      const below = window.innerHeight - r.bottom
      const wanted = Math.min(suggestions.length * 36 + 10, 264)
      const up = below < wanted + 12 && r.top > below
      const width = Math.min(Math.max(r.width, 288), window.innerWidth - 16)

      setPos({
        left: Math.max(8, Math.min(r.left, window.innerWidth - width - 8)),
        width,
        maxHeight: Math.max(108, Math.min(264, (up ? r.top : below) - 12)),
        ...(up ? { bottom: window.innerHeight - r.top + 4 } : { top: r.bottom + 4 }),
      })
    }

    place()
    window.addEventListener('scroll', place, true)
    window.addEventListener('resize', place)

    return () => {
      window.removeEventListener('scroll', place, true)
      window.removeEventListener('resize', place)
    }
  }, [listOpen, suggestions.length, values.length])

  // Escape closes the list first. Native, so it runs before a dialog's own
  // Escape listener and the dialog stays open with what was typed.
  useEffect(() => {
    const el = inputRef.current
    if (!el || !listOpen) return

    const onKey = (e: KeyboardEvent) => {
      if (e.key !== 'Escape') return
      e.stopPropagation()
      setOpen(false)
      setActive(-1)
    }
    el.addEventListener('keydown', onKey)

    return () => el.removeEventListener('keydown', onKey)
  }, [listOpen])

  return (
    <div ref={box} className="relative flex min-h-11 flex-1 flex-wrap items-center gap-1 rounded-lg border border-border bg-surface-1 px-1.5 py-1 transition-colors focus-within:border-accent-500 md:min-h-9">
      {values.map((v, i) => {
        const issue = validateToken(v, tokens, slot)

        return (
          <span
            key={`${v}-${i}`}
            title={issue?.reason}
            className={clsx(
              'inline-flex items-center gap-1 rounded-md px-1.5 py-0.5 font-mono text-xs',
              issue
                ? 'bg-danger/15 text-danger ring-1 ring-danger/40'
                : 'bg-surface-2 text-foreground',
            )}
          >
            {issue && <TriangleAlert aria-hidden className="size-3 shrink-0" strokeWidth={2} />}
            {v}
            <button
              type="button"
              aria-label={`Remove ${v}`}
              className={CHIP_REMOVE}
              onClick={() => onChange(values.filter((_, j) => j !== i))}
            >
              <X aria-hidden className="size-3" strokeWidth={2} />
            </button>
          </span>
        )
      })}

      <input
        ref={inputRef}
        aria-label={label ?? SLOT_LABEL[slot]}
        role="combobox"
        aria-autocomplete="list"
        aria-expanded={listOpen}
        aria-controls={listOpen ? listId : undefined}
        aria-activedescendant={listOpen && active >= 0 ? `${listId}-${active}` : undefined}
        value={draft}
        placeholder={values.length === 0 ? placeholder : ''}
        onChange={(e) => {
          setDraft(e.target.value)
          setOpen(true)
          setActive(-1)
        }}
        // Opens on a click or on typing, not on focus alone: a dialog puts
        // focus in its first field, and a list nobody asked for covered the
        // rest of the form.
        onClick={() => setOpen(true)}
        onBlur={() => setTimeout(() => setOpen(false), 120)}
        onKeyDown={(e) => {
          if ((e.key === 'ArrowDown' || e.key === 'ArrowUp') && suggestions.length > 0) {
            e.preventDefault()
            setOpen(true)
            const step = e.key === 'ArrowDown' ? 1 : -1
            setActive((i) => (i < 0 ? (step > 0 ? 0 : suggestions.length - 1) : (i + step + suggestions.length) % suggestions.length))

            return
          }

          if (e.key === 'Enter' || e.key === ',') {
            e.preventDefault()
            if (e.key === 'Enter' && listOpen && active >= 0 && suggestions[active]) pick(suggestions[active])
            else add(suggestions.length === 1 && draft !== '' ? suggestions[0] : draft)
          }

          if (e.key === 'Backspace' && draft === '' && values.length > 0) {
            onChange(values.slice(0, -1))
          }
        }}
        className="bare min-w-24 flex-1 bg-transparent px-1 py-0.5 font-mono text-xs outline-none placeholder:text-muted-foreground"
      />

      {listOpen && pos && typeof document !== 'undefined' && createPortal(
        <ul
          id={listId}
          role="listbox"
          aria-label="Suggestions"
          style={pos}
          className="fixed z-[70] overflow-y-auto rounded-lg border border-border bg-surface-0 p-1 shadow-raised"
        >
          {suggestions.map((s, i) => (
            <li
              key={s}
              id={`${listId}-${i}`}
              role="option"
              aria-selected={i === active}
              className={clsx(
                'flex min-h-11 cursor-pointer items-center justify-between gap-3 rounded-md px-2.5 py-1 md:min-h-9',
                i === active ? 'bg-surface-2' : 'hover:bg-surface-2',
              )}
              // mousedown, not click: the field must not lose focus to the list.
              onMouseDown={(e) => {
                e.preventDefault()
                pick(s)
              }}
            >
              <span className="min-w-0 truncate font-mono text-xs">{s}</span>
              <span className="shrink-0 text-xs text-muted-foreground">{kindOf(s, tokens)}</span>
            </li>
          ))}
        </ul>,
        document.body,
      )}
    </div>
  )
}

function kindOf(token: string, tokens: Tokens): string {
  if (tokens.users.includes(token)) return 'user'
  if (tokens.groups.includes(token)) return 'group'
  if (tokens.tags.includes(token)) return 'tag'
  if (tokens.hosts.includes(token)) return 'host'

  return 'autogroup'
}
