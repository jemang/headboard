import { useEffect, useId, useRef, useState, type ReactNode } from 'react'
import { createPortal } from 'react-dom'
import { AlertTriangle, Check, ChevronDown, ChevronLeft, ChevronRight, Copy, MoreVertical, X } from 'lucide-react'
import { isCancelledSudo } from '../lib/api'
import { cn } from '../lib/cn'
import { copyText } from '../lib/clipboard'
import { useModal } from '../lib/modal'

/**
 * Status is a dot *plus* a label. Colour never carries meaning on its own.
 *
 * `bad` is opt-in because most "not ok" states here are merely absent — a
 * device that is offline, an identity not yet linked — and those read better
 * grey than red. A failed assertion is the other kind, and says so.
 */
export function Status({
  ok,
  label,
  warn,
  bad,
}: {
  ok: boolean
  label: string
  warn?: boolean
  bad?: boolean
}) {
  return (
    <span className="inline-flex items-start gap-1.5">
      <span
        aria-hidden
        className={cn(
          'mt-1.5 size-2 shrink-0 rounded-full',
          bad ? 'bg-danger' : warn ? 'bg-warn' : ok ? 'bg-ok' : 'bg-muted-foreground/40',
        )}
      />
      <span className={cn('text-sm', bad && 'text-danger', !ok && !warn && !bad && 'text-muted-foreground')}>
        {label}
      </span>
    </span>
  )
}

export function Badge({
  children,
  tone = 'neutral',
}: {
  children: ReactNode
  tone?: 'neutral' | 'accent' | 'warn' | 'danger'
}) {
  return (
    <span
      className={cn(
        'badge inline-flex h-auto items-center rounded-md border-0 px-1.5 py-0.5 font-mono text-xs font-medium',
        tone === 'neutral' && 'bg-surface-2 text-muted-foreground',
        tone === 'accent' && 'bg-accent-500/15 text-accent-700 dark:text-accent-400',
        tone === 'warn' && 'bg-warn/15 text-warn',
        tone === 'danger' && 'bg-danger/15 text-danger',
      )}
    >
      {children}
    </span>
  )
}

/**
 * Technical values are monospace and copy on click.
 *
 * `compact` is for values too long to show twice — an enrolment command sitting
 * next to its own copy button. It renders as an icon with an accessible label
 * rather than the value clipped to a single character, which is what a long
 * string did to this control.
 */
export function Mono({
  value,
  className,
  compact,
  label,
}: {
  value: string
  className?: string
  compact?: boolean
  label?: string
}) {
  const [copied, setCopied] = useState(false)

  useEffect(() => {
    if (!copied) return

    const t = setTimeout(() => setCopied(false), 1200)

    return () => clearTimeout(t)
  }, [copied])

  return (
    <button
      type="button"
      title={copied ? 'Copied' : label ? `Copy ${label}` : `Copy ${value}`}
      onClick={() => {
        void copyText(value).then(setCopied)
      }}
      className={cn(
        // min-h-6: at least 24px tall to tap (WCAG 2.2 target size) without loosening a list of addresses;
        // on a phone, where this is the copy control, the 44px thumb floor.
        'group inline-flex min-h-6 min-w-6 items-center gap-1 rounded px-1 font-mono text-xs transition-colors hover:bg-surface-2 max-md:min-h-11',
        // Standalone copy buttons are controls and share the control size.
        compact && 'size-11 justify-center rounded-lg border border-border px-0 md:size-9',
        copied && 'bg-ok/15 text-ok',
        className,
      )}
    >
      {/* The value stays put while copying — swapping it for the word
          "copied" made a column of addresses jump. */}
      {!compact && <span>{value}</span>}
      {copied ? (
        <Check aria-hidden className={cn('shrink-0', compact ? 'size-4' : 'size-3')} strokeWidth={2} />
      ) : (
        <Copy
          aria-hidden
          className={cn(
            'shrink-0 transition-opacity',
            compact
              ? 'size-4'
              : 'size-3 opacity-0 group-hover:opacity-60 group-focus-visible:opacity-60',
          )}
          strokeWidth={1.5}
        />
      )}
      <span className="sr-only">
        {copied ? 'copied' : `copy ${label ?? value}`}
      </span>
    </button>
  )
}

export function Button({
  children,
  onClick,
  variant = 'default',
  disabled,
  type = 'button',
  className,
  icon: Icon,
  title,
  ariaLabel,
}: {
  children: ReactNode
  onClick?: () => void
  variant?: 'default' | 'primary' | 'danger' | 'danger-solid' | 'ghost'
  disabled?: boolean
  type?: 'button' | 'submit'
  className?: string
  /** A lucide icon component. Always alongside the label, never instead. */
  icon?: React.ComponentType<{ className?: string; strokeWidth?: number; 'aria-hidden'?: boolean }>
  title?: string
  /** Names the target when the visible label alone is ambiguous in a list. */
  ariaLabel?: string
}) {
  return (
    <button
      type={type}
      disabled={disabled}
      onClick={onClick}
      title={title}
      aria-label={ariaLabel}
      className={cn(
        // One control height for every button and field: 40px on a phone (a 2px invisible
        // margin makes the tap area 44px), 36px on desktop.
        'btn relative inline-flex h-11 min-h-0 items-center gap-1.5 rounded-lg px-3 text-sm font-medium shadow-none md:h-9',
        'transition-[background-color,border-color,opacity] duration-100',
        'disabled:cursor-not-allowed disabled:opacity-50',
        variant === 'default' &&
          'border border-border bg-surface-1 hover:border-accent-500/40 hover:bg-surface-2 active:bg-surface-2',
        // Deep teal with white text in light, bright teal with ink text in dark.
        variant === 'primary' && 'border-0 bg-accent-700 text-white hover:bg-accent-600 active:bg-accent-700 dark:bg-accent-500 dark:text-slate-950 dark:hover:bg-accent-400',
        // Outlined in lists and sheets; solid red is kept for the final confirm.
        variant === 'danger' && 'border border-danger/50 bg-transparent text-danger hover:bg-danger/10 active:bg-danger/15',
        variant === 'danger-solid' && 'bg-danger text-white hover:opacity-90 active:opacity-80',
        variant === 'ghost' && 'text-muted-foreground hover:bg-surface-2 hover:text-foreground',
        className,
      )}
    >
      {Icon && <Icon aria-hidden className="size-4 shrink-0" strokeWidth={1.5} />}
      {children}
    </button>
  )
}

/**
 * Small icon-only button for everyday actions (edit, rename, delete, view,
 * close). The label is the accessible name and the hover tooltip. 32px to look
 * at; on a phone an invisible hit area grows it to 44px.
 */
export function IconButton({
  icon: Icon,
  label,
  onClick,
  variant = 'default',
  disabled,
  className,
}: {
  icon: React.ComponentType<{ className?: string; strokeWidth?: number; 'aria-hidden'?: boolean }>
  label: string
  onClick?: () => void
  variant?: 'default' | 'danger' | 'ghost'
  disabled?: boolean
  className?: string
}) {
  return (
    <button
      type="button"
      aria-label={label}
      title={label}
      disabled={disabled}
      onClick={onClick}
      className={cn(
        'relative inline-grid size-11 shrink-0 place-items-center rounded-lg transition-colors md:size-9',
        'disabled:cursor-not-allowed disabled:opacity-40',
        variant === 'default' && 'border border-border bg-surface-1 text-muted-foreground hover:bg-surface-2 hover:text-foreground',
        variant === 'ghost' && 'text-muted-foreground hover:bg-surface-2 hover:text-foreground',
        variant === 'danger' && 'border border-danger/40 text-danger hover:bg-danger/10',
        className,
      )}
    >
      <Icon aria-hidden className="size-4" strokeWidth={1.5} />
    </button>
  )
}

type IconType = React.ComponentType<{ className?: string; strokeWidth?: number; 'aria-hidden'?: boolean }>

export interface MenuItem {
  label: string
  icon?: IconType
  onSelect: () => void
  danger?: boolean
  /** Listed but not usable; `hint` says why, under the label. */
  disabled?: boolean
  hint?: string
  /** A rule above this item, to set destructive actions apart. */
  separated?: boolean
}

/**
 * A dropdown for actions that are rare or destructive, so a row or a footer
 * stays calm. The trigger is ⋮, or a labelled button when `text` is given.
 * Every item keeps its label; the icon only leads it.
 *
 * The list is portaled and fixed, so a table's or drawer's overflow cannot
 * clip it, and it opens upward when there is no room below. Closes on Escape,
 * Tab, a pick, a scroll, and a press anywhere outside it.
 */
export function Menu({
  label,
  items,
  text,
  icon: TriggerIcon,
  className,
}: {
  label: string
  items: MenuItem[]
  /** Visible trigger label ("More"); without it the trigger is a ⋮ icon. */
  text?: string
  icon?: IconType
  className?: string
}) {
  const [pos, setPos] = useState<React.CSSProperties | null>(null)
  const open = pos !== null
  const trigger = useRef<HTMLButtonElement>(null)
  const list = useRef<HTMLDivElement>(null)

  const close = (refocus = true) => {
    setPos(null)
    if (refocus) trigger.current?.focus()
  }

  const toggle = () => {
    if (open || !trigger.current) return close(false)

    const r = trigger.current.getBoundingClientRect()
    const below = window.innerHeight - r.bottom
    const up = below < items.length * 44 + 16 && r.top > below

    setPos({
      ...(up ? { bottom: window.innerHeight - r.top + 4 } : { top: r.bottom + 4 }),
      // Right edges line up unless that would push the list off the left of the screen.
      ...(r.right >= 232 ? { right: window.innerWidth - r.right } : { left: r.left }),
    })
  }

  useEffect(() => {
    if (!open) return

    enabledItems(list.current)[0]?.focus({ preventScroll: true })

    const onDown = (e: PointerEvent) => {
      const t = e.target as Node
      if (!list.current?.contains(t) && !trigger.current?.contains(t)) setPos(null)
    }
    const onMove = (e: Event) => {
      if (e.type === 'scroll' && list.current?.contains(e.target as Node)) return
      setPos(null)
    }

    document.addEventListener('pointerdown', onDown)
    window.addEventListener('scroll', onMove, true)
    window.addEventListener('resize', onMove)

    return () => {
      document.removeEventListener('pointerdown', onDown)
      window.removeEventListener('scroll', onMove, true)
      window.removeEventListener('resize', onMove)
    }
  }, [open])

  const onKeyDown = (e: React.KeyboardEvent) => {
    if (e.key === 'Escape' || e.key === 'Tab') {
      e.preventDefault()
      e.stopPropagation()
      close()

      return
    }

    const options = enabledItems(list.current)
    const at = options.indexOf(document.activeElement as HTMLElement)
    const next =
      e.key === 'ArrowDown' ? options[(at + 1) % options.length]
      : e.key === 'ArrowUp' ? options[(at - 1 + options.length) % options.length]
      : e.key === 'Home' ? options[0]
      : e.key === 'End' ? options[options.length - 1]
      : undefined

    if (next) {
      e.preventDefault()
      next.focus()
    }
  }

  return (
    <>
      <button
        ref={trigger}
        type="button"
        aria-label={label}
        title={text ? undefined : label}
        aria-haspopup="menu"
        aria-expanded={open}
        onClick={toggle}
        className={cn(
          'relative shrink-0 transition-colors',
          text
            ? 'btn inline-flex h-11 min-h-0 items-center gap-1.5 rounded-lg border border-border bg-surface-1 px-3 text-sm font-medium shadow-none hover:border-accent-500/40 hover:bg-surface-2 md:h-9'
            : 'inline-grid size-11 place-items-center rounded-lg text-muted-foreground hover:bg-surface-2 hover:text-foreground md:size-9',
          open && 'bg-surface-2',
          className,
        )}
      >
        {text ? (
          <>
            {TriggerIcon && <TriggerIcon aria-hidden className="size-4 shrink-0" strokeWidth={1.5} />}
            {text}
            <ChevronDown aria-hidden className={cn('size-4 shrink-0 text-muted-foreground transition-transform duration-100', open && 'rotate-180')} strokeWidth={1.5} />
          </>
        ) : (
          <MoreVertical aria-hidden className="size-4" strokeWidth={1.5} />
        )}
      </button>
      {open && portal(
        <div
          ref={list}
          role="menu"
          aria-label={label}
          style={pos}
          onKeyDown={onKeyDown}
          className="fixed z-[60] max-h-[min(24rem,calc(100dvh-1rem))] min-w-48 max-w-[calc(100vw-1rem)] overflow-y-auto rounded-lg border border-border bg-surface-0 p-1 shadow-raised animate-rise"
        >
          {items.map((it) => (
            <div key={it.label} role="none">
              {it.separated && <div role="separator" className="mx-1 my-1 border-t border-border" />}
              <button
                type="button"
                role="menuitem"
                aria-disabled={it.disabled || undefined}
                onClick={() => {
                  if (it.disabled) return
                  close()
                  it.onSelect()
                }}
                className={cn(
                  'flex min-h-11 w-full items-center gap-2.5 rounded-md px-3 py-1.5 text-left text-sm outline-none transition-colors md:min-h-9',
                  it.disabled
                    ? 'cursor-not-allowed text-muted-foreground'
                    : it.danger
                      ? 'text-danger hover:bg-danger/10 focus-visible:bg-danger/10'
                      : 'hover:bg-surface-2 focus-visible:bg-surface-2',
                )}
              >
                {it.icon && <it.icon aria-hidden className={cn('size-4 shrink-0', it.disabled && 'opacity-50')} strokeWidth={1.5} />}
                <span className="min-w-0">
                  <span className={cn('block', it.disabled && 'opacity-60')}>{it.label}</span>
                  {it.hint && <span className="block text-xs text-muted-foreground">{it.hint}</span>}
                </span>
              </button>
            </div>
          ))}
        </div>,
      )}
    </>
  )
}

function enabledItems(list: HTMLElement | null) {
  return [...(list?.querySelectorAll<HTMLElement>('[role="menuitem"]:not([aria-disabled])') ?? [])]
}

/**
 * The one select: the browser's own control (so a phone gets its wheel and a
 * keyboard its type-ahead) under our border, height and chevron. `className`
 * sizes the wrapper.
 */
export function Select({
  value,
  onChange,
  children,
  className,
  disabled,
  id,
  invalid,
  'aria-label': ariaLabel,
  'aria-describedby': describedBy,
}: {
  value: string | number
  onChange: (v: string) => void
  children: ReactNode
  className?: string
  disabled?: boolean
  id?: string
  invalid?: boolean
  'aria-label'?: string
  'aria-describedby'?: string
}) {
  return (
    <span className={cn('relative inline-flex min-w-0 max-w-full', className)}>
      <select
        id={id}
        aria-label={ariaLabel}
        aria-describedby={describedBy}
        aria-invalid={invalid || undefined}
        value={value}
        disabled={disabled}
        onChange={(e) => onChange(e.target.value)}
        className={cn(
          'h-11 w-full min-w-0 appearance-none truncate rounded-lg border border-border bg-surface-1 pl-3 pr-9 text-sm md:h-9',
          'transition-colors hover:border-accent-500/40 focus:border-accent-500 focus:outline-none',
          'disabled:cursor-not-allowed disabled:text-muted-foreground disabled:hover:border-border',
          invalid && 'border-danger focus:border-danger',
        )}
      >
        {children}
      </select>
      <ChevronDown aria-hidden className={cn('pointer-events-none absolute right-2.5 top-1/2 size-4 -translate-y-1/2 text-muted-foreground', disabled && 'opacity-40')} strokeWidth={1.5} />
    </span>
  )
}

/**
 * Previous and Next over a list the server pages by cursor. There is no total
 * to count pages from, so it says which rows are on screen and the page number.
 */
export function Pager({
  page,
  shown,
  pageSize,
  sizes = [10, 20, 50],
  onPageSize,
  hasNext,
  onPrev,
  onNext,
  busy,
}: {
  /** 1-based. */
  page: number
  /** Rows on this page. */
  shown: number
  pageSize: number
  sizes?: number[]
  onPageSize: (size: number) => void
  hasNext: boolean
  onPrev: () => void
  onNext: () => void
  busy?: boolean
}) {
  const first = (page - 1) * pageSize + 1

  return (
    <nav aria-label="Pagination" className="flex flex-wrap items-center justify-between gap-x-4 gap-y-2 text-sm text-muted-foreground">
      <p aria-live="polite" className="tabular-nums">
        {shown === 0 ? 'Nothing on this page' : `Showing ${first}–${first + shown - 1}`}
      </p>
      <div className="flex items-center gap-2">
        <Select aria-label="Rows per page" value={pageSize} onChange={(v) => onPageSize(Number(v))} className="text-foreground">
          {sizes.map((n) => <option key={n} value={n}>{n} per page</option>)}
        </Select>
        <IconButton icon={ChevronLeft} label="Previous page" disabled={page <= 1 || busy} onClick={onPrev} />
        <span className="min-w-14 text-center tabular-nums text-foreground">Page {page}</span>
        <IconButton icon={ChevronRight} label="Next page" disabled={!hasNext || busy} onClick={onNext} />
      </div>
    </nav>
  )
}

/**
 * A labelled form control: label above, then the control, the hint, and the
 * error under it when there is one. `group` is for a
 * control made of several parts (a tag box), where a wrapping <label> would
 * send a click on the label to the first button inside.
 */
export function FormField({
  label,
  hint,
  error,
  children,
  className,
  group,
}: {
  label: ReactNode
  hint?: ReactNode
  error?: ReactNode
  children: ReactNode
  className?: string
  group?: boolean
}) {
  const body = (
    <>
      <span className="block text-sm font-medium">{label}</span>
      <div className="mt-1.5">{children}</div>
      {hint && <p className="mt-1.5 text-xs text-muted-foreground">{hint}</p>}
      {error && <p role="alert" className="mt-1 text-xs text-danger">{error}</p>}
    </>
  )

  return group
    ? <div role="group" aria-label={typeof label === 'string' ? label : undefined} className={cn('block', className)}>{body}</div>
    : <label className={cn('block', className)}>{body}</label>
}

export function Input({
  value,
  onChange,
  placeholder,
  className,
  type = 'text',
  onKeyDown,
  autoFocus,
  id,
  'aria-label': ariaLabel,
  'aria-describedby': describedBy,
  invalid,
}: {
  value: string
  onChange: (v: string) => void
  placeholder?: string
  className?: string
  type?: string
  onKeyDown?: (e: React.KeyboardEvent<HTMLInputElement>) => void
  autoFocus?: boolean
  id?: string
  /** For an input with no visible <label> around it. A placeholder is not a name. */
  'aria-label'?: string
  'aria-describedby'?: string
  /** Marks the value as refused, for screen readers and with the danger border. */
  invalid?: boolean
}) {
  return (
    <input
      id={id}
      aria-label={ariaLabel}
      aria-describedby={describedBy}
      aria-invalid={invalid || undefined}
      type={type}
      value={value}
      placeholder={placeholder}
      onChange={(e) => onChange(e.target.value)}
      onKeyDown={onKeyDown}
      // eslint-disable-next-line jsx-a11y/no-autofocus
      autoFocus={autoFocus}
      className={cn(
        'input h-11 min-h-0 rounded-lg border border-border bg-surface-1 px-3 text-sm shadow-none md:h-9',
        'transition-colors placeholder:text-muted-foreground',
        'focus:border-accent-500 focus:outline-none',
        invalid && 'border-danger focus:border-danger',
        className,
      )}
    />
  )
}

/**
 * Detail lives in a sheet rather than a page, so the list stays in view. On a
 * phone the sheet fills the screen and its actions sit in a footer within
 * thumb reach.
 */
export function Drawer({
  open,
  onClose,
  title,
  subtitle,
  icon: Icon,
  actions,
  children,
}: {
  open: boolean
  onClose: () => void
  title: string
  subtitle?: ReactNode
  /** What the sheet is about (a device, a person), shown in a soft circle before the title. */
  icon?: React.ComponentType<{ className?: string; strokeWidth?: number; 'aria-hidden'?: boolean }>
  /** Rendered in a sticky footer; destructive actions go last. */
  actions?: ReactNode
  children: ReactNode
}) {
  const panel = useRef<HTMLElement>(null)
  useModal(open, panel, onClose)

  if (!open) return null

  return portal(
    <div className="fixed inset-0 z-40 flex justify-end">
      <button
        type="button"
        aria-label="Close"
        tabIndex={-1}
        className="absolute inset-0 bg-black/50 animate-fade-in"
        onClick={onClose}
      />
      <aside
        ref={panel}
        role="dialog"
        aria-modal="true"
        aria-label={title}
        className="relative z-50 flex h-full w-full flex-col border-border bg-surface-0 shadow-raised outline-none animate-slide-in md:max-w-xl md:border-l"
      >
        <header className="flex items-start justify-between gap-4 border-b border-border bg-surface-0/95 px-4 pb-3 pt-[max(0.75rem,env(safe-area-inset-top))] backdrop-blur md:px-5 md:py-4">
          <div className="flex min-w-0 items-start gap-3">
            {Icon && (
              <span aria-hidden className="grid size-10 shrink-0 place-items-center rounded-full bg-accent-500/12 text-accent-700 dark:text-accent-400">
                <Icon className="size-5" strokeWidth={1.6} />
              </span>
            )}
            <div className="min-w-0">
              <h2 className="truncate text-display font-semibold">{title}</h2>
              {subtitle && <div className="mt-1 text-sm text-muted-foreground">{subtitle}</div>}
            </div>
          </div>
          <IconButton icon={X} label="Close" variant="ghost" onClick={onClose} />
        </header>
        <div className="min-h-0 flex-1 overflow-y-auto px-4 py-4 md:px-5">{children}</div>
        {actions && (
          <footer className="flex flex-wrap gap-2 border-t border-border bg-surface-1 px-4 pb-[max(0.75rem,env(safe-area-inset-bottom))] pt-3 md:px-5">
            {actions}
          </footer>
        )}
      </aside>
    </div>,
  )
}

/** Modals render into <body> so the app behind them can be made inert; on the server there is no body, so they render in place. */
function portal(node: ReactNode) {
  return typeof document === 'undefined' ? node : createPortal(node, document.body)
}

/** Every destructive confirm names the thing being destroyed. */
export function Confirm({
  open,
  title,
  body,
  confirmLabel,
  onConfirm,
  onCancel,
  busy = false,
}: {
  open: boolean
  title: string
  body: ReactNode
  confirmLabel: string
  onConfirm: () => void
  onCancel: () => void
  /** The confirmed request is running; a second click would send it again. */
  busy?: boolean
}) {
  // Focus starts on the safe choice: Cancel is the dialog's first control,
  // and useModal focuses the first control.
  const dialog = useRef<HTMLDivElement>(null)
  useModal(open, dialog, onCancel, 'first')

  if (!open) return null

  return portal(
    <div className="fixed inset-0 z-50 flex items-end justify-center p-4 sm:items-center">
      <button type="button" aria-label="Cancel" tabIndex={-1} className="absolute inset-0 bg-black/50 animate-fade-in" onClick={onCancel} />
      <div
        ref={dialog}
        role="alertdialog"
        aria-modal="true"
        aria-label={title}
        className="relative z-50 w-full max-w-md rounded-xl border border-border bg-surface-0 p-5 pb-[max(1.25rem,env(safe-area-inset-bottom))] shadow-raised animate-rise"
      >
        <h3 className="text-title">{title}</h3>
        <div className="mt-2 text-sm text-muted-foreground">{body}</div>
        <div className="mt-5 flex justify-end gap-2">
          <Button onClick={onCancel}>Cancel</Button>
          <Button variant="danger-solid" onClick={onConfirm} disabled={busy}>
            {confirmLabel}
          </Button>
        </div>
      </div>
    </div>,
  )
}

const noop = () => {}

/**
 * A form or a one-time secret in a dialog: the task gets the screen and the
 * page behind does not move. A sheet from the bottom on a phone, centred on a
 * desktop. With `onSubmit` the body and footer are one <form>, so Enter in a
 * field submits. `dismissible={false}` is for a secret shown once: Escape and
 * the backdrop do nothing, only the footer closes it.
 */
export function Modal({
  open,
  onClose,
  title,
  description,
  icon: Icon,
  children,
  footer,
  onSubmit,
  size = 'md',
  dismissible = true,
}: {
  open: boolean
  onClose: () => void
  title: string
  description?: ReactNode
  icon?: IconType
  children: ReactNode
  /** Buttons, right-aligned: the safe choice first, the action last. */
  footer?: ReactNode
  onSubmit?: () => void
  size?: 'md' | 'lg'
  dismissible?: boolean
}) {
  const panel = useRef<HTMLDivElement>(null)
  const heading = useId()
  useModal(open, panel, dismissible ? onClose : noop)

  // After useModal has focused the panel: a form starts in its first field.
  useEffect(() => {
    if (!open) return
    panel.current
      ?.querySelector<HTMLElement>('[data-modal-body] :is(input, select, textarea):not([disabled])')
      ?.focus({ preventScroll: true })
  }, [open])

  if (!open) return null

  const body = (
    <>
      <div data-modal-body className="min-h-0 flex-1 space-y-4 overflow-y-auto px-5 py-4">{children}</div>
      {footer && (
        <footer className="flex flex-wrap justify-end gap-2 border-t border-border bg-surface-1 px-5 pb-[max(0.75rem,env(safe-area-inset-bottom))] pt-3 sm:rounded-b-xl">
          {footer}
        </footer>
      )}
    </>
  )

  return portal(
    <div className="fixed inset-0 z-50 flex items-end justify-center sm:items-center sm:p-4">
      <button
        type="button"
        aria-label="Close"
        tabIndex={-1}
        className={cn('absolute inset-0 bg-black/50 animate-fade-in', !dismissible && 'cursor-default')}
        onClick={dismissible ? onClose : undefined}
      />
      <div
        ref={panel}
        role="dialog"
        aria-modal="true"
        aria-labelledby={heading}
        className={cn(
          'relative z-50 flex max-h-[calc(100dvh-1.5rem)] w-full flex-col rounded-t-2xl border border-border bg-surface-0 shadow-raised outline-none animate-rise sm:rounded-xl',
          size === 'lg' ? 'sm:max-w-2xl' : 'sm:max-w-md',
        )}
      >
        <header className="flex items-start gap-3 px-5 pt-5">
          {Icon && (
            <span aria-hidden className="grid size-9 shrink-0 place-items-center rounded-full bg-accent-500/12 text-accent-700 dark:text-accent-400">
              <Icon className="size-4" strokeWidth={1.6} />
            </span>
          )}
          <div className="min-w-0 flex-1">
            <h2 id={heading} className="text-title">{title}</h2>
            {description && <p className="mt-1 text-sm text-muted-foreground">{description}</p>}
          </div>
          {dismissible && <IconButton icon={X} label="Close" variant="ghost" onClick={onClose} className="-mr-2 -mt-2" />}
        </header>
        {onSubmit ? (
          <form
            className="flex min-h-0 flex-1 flex-col"
            onSubmit={(e) => {
              e.preventDefault()
              onSubmit()
            }}
          >
            {body}
          </form>
        ) : (
          <div className="flex min-h-0 flex-1 flex-col">{body}</div>
        )}
      </div>
    </div>,
  )
}

export function Empty({
  title,
  hint,
  icon: Icon,
  action,
}: {
  title: string
  hint?: ReactNode
  icon?: React.ComponentType<{ className?: string; strokeWidth?: number; 'aria-hidden'?: boolean }>
  action?: ReactNode
}) {
  return (
    <div className="rounded-xl border border-dashed border-border bg-surface-1/40 px-6 py-12 text-center [td_&]:border-0 [td_&]:bg-transparent">
      {Icon && (
        <Icon aria-hidden className="mx-auto mb-3 size-6 text-muted-foreground" strokeWidth={1.25} />
      )}
      <p className="text-sm font-medium">{title}</p>
      {hint && <p className="mx-auto mt-1 max-w-sm text-sm text-muted-foreground">{hint}</p>}
      {action && <div className="mt-4 flex justify-center">{action}</div>}
    </div>
  )
}

export function ErrorNote({ error }: { error: unknown }) {
  if (isCancelledSudo(error)) return null

  const message = error instanceof Error ? error.message : String(error)

  return (
    <div className="alert flex items-start gap-2 rounded-lg border border-danger/40 bg-danger/10 px-3 py-2 text-sm text-danger shadow-none">
      <AlertTriangle aria-hidden className="mt-0.5 size-4 shrink-0" strokeWidth={1.5} />
      <span className="min-w-0 break-words">{message}</span>
    </div>
  )
}

export function Section({ title, children, actions, id, tip }: { title: string; children: ReactNode; actions?: ReactNode; id?: string; tip?: ReactNode }) {
  return (
    // A titled block, not a card: the table or list inside is the only frame,
    // so nothing ends up as a card inside a card.
    <section id={id} className="scroll-mt-24 space-y-3">
      <div className="flex min-h-8 flex-wrap items-center justify-between gap-x-3 gap-y-1">
        {/* The ⓘ sits beside the title it explains; actions stay at the far end. */}
        <h2 className="flex shrink-0 items-center gap-1.5 text-title text-foreground">
          {title}
          {tip}
        </h2>
        {actions}
      </div>
      {children}
    </section>
  )
}

/**
 * One fact in a details list: the term on the left, the value on the right,
 * and the control that changes it, when there is one, at the trailing edge.
 */
export function DetailRow({ term, action, children }: { term: string; action?: ReactNode; children: ReactNode }) {
  return (
    <div className="grid grid-cols-[6.5rem_1fr] items-center gap-3 px-3 py-2.5">
      <dt className="text-xs text-muted-foreground">{term}</dt>
      {action ? (
        <dd className="flex min-w-0 flex-wrap items-center justify-between gap-x-3 gap-y-2">
          <div className="min-w-0">{children}</div>
          {action}
        </dd>
      ) : (
        <dd className="min-w-0">{children}</dd>
      )}
    </div>
  )
}

/** Text that names environment variables: each HEADBOARD_… or HEADSCALE_… name is set in mono (Mono Means Technical). */
export function EnvText({ text }: { text: string }) {
  return (
    <>
      {text.split(/((?:HEADBOARD|HEADSCALE)_[A-Z_]+)/).map((part, i) =>
        i % 2 === 1 ? <code key={i} className="font-mono text-[0.95em]">{part}</code> : part,
      )}
    </>
  )
}
