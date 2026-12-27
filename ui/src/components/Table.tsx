import type { ReactNode } from 'react'
import { cn } from '../lib/cn'

/**
 * The table frame Devices, People and Keys all share.
 *
 * They each used to declare the same `overflow-x-auto rounded-lg border` and
 * `thead` markup with slightly different padding. Loading and empty states go
 * *inside* the frame rather than replacing it, so the page does not jump
 * between states.
 */
export function Table({
  columns,
  children,
  className,
  bodies = false,
  fit = false,
}: {
  columns: (string | { label: string; align?: 'left' | 'right'; width?: string })[]
  children: ReactNode
  className?: string
  /** Children are `GroupBody` sections rather than rows. */
  bodies?: boolean
  /**
   * The table never grows past its frame: columns take their `width` (a
   * Tailwind width class; the rest share what is left) and cell content wraps.
   * For cells that hold a variable number of chips, where growing the table to
   * fit one long row would push the other columns off screen.
   */
  fit?: boolean
}) {
  return (
    <div className={cn('overflow-x-auto rounded-xl border border-border bg-surface-1 shadow-card', className)}>
      <table className={cn('w-full text-sm', fit ? 'table-fixed' : 'min-w-max')}>
        <thead>
          <tr>
            {columns.map((c) => {
              const col: { label: string; align?: 'left' | 'right'; width?: string } = typeof c === 'string' ? { label: c } : c

              return (
                <th
                  key={col.label}
                  scope="col"
                  className={cn(
                    // Sticky so column names survive a long device list.
                    'sticky top-0 z-10 bg-surface-2/95 px-4 py-3 text-eyebrow font-semibold uppercase text-muted-foreground backdrop-blur',
                    col.align === 'right' ? 'text-right' : 'text-left',
                    col.width,
                  )}
                >
                  {col.label}
                </th>
              )
            })}
          </tr>
        </thead>
        {bodies ? children : <tbody>{children}</tbody>}
      </table>
    </div>
  )
}

/**
 * A row. `onClick` makes the whole row clickable for a mouse. Keyboard and
 * screen-reader users open it through a real button inside it (mark it
 * data-row-open): a row with role="button" around copy buttons would nest
 * interactive content. A click on that button bubbles here, so it needs no
 * handler of its own.
 */
export function Row({
  children,
  onClick,
  label,
  rowKey,
}: {
  children: ReactNode
  onClick?: () => void
  /** What activating this row does, for screen readers. */
  label?: string
  /** Identifies the row across re-renders (see useKeepRowFocus). */
  rowKey?: string
}) {
  if (!onClick) {
    return <tr className="border-t border-border">{children}</tr>
  }

  return (
    <tr
      data-row-key={rowKey}
      data-row-label={label}
      onClick={onClick}
      className="cursor-pointer border-t border-border transition-colors hover:bg-accent-500/8 focus-within:bg-accent-500/10 active:bg-surface-2"
    >
      {children}
    </tr>
  )
}

export function Cell({
  children,
  align,
  muted,
  className,
}: {
  children: ReactNode
  align?: 'left' | 'right'
  muted?: boolean
  className?: string
}) {
  return (
    <td
      className={cn(
        'px-4 py-3 align-middle',
        align === 'right' && 'text-right',
        muted && 'text-muted-foreground',
        className,
      )}
    >
      {children}
    </td>
  )
}

/** A full-width row for the empty and loading states, keeping the frame. */
export function SpanRow({ columns, children }: { columns: number; children: ReactNode }) {
  return (
    <tr className="border-t border-border">
      <td colSpan={columns} className="px-3 py-10 text-center">
        {children}
      </td>
    </tr>
  )
}

/**
 * A titled group of rows inside one table, so the columns of every group line
 * up under the same header. The title row is a row-group header for screen
 * readers ("Online, 8 devices").
 */
export function GroupBody({
  columns,
  title,
  group,
  children,
}: {
  columns: number
  title: ReactNode
  /** Names the group, so focus can fall back to its own header (see useKeepRowFocus). */
  group?: string
  children: ReactNode
}) {
  return (
    <tbody data-group={group}>
      <tr className="border-t border-border bg-surface-2/60">
        <th colSpan={columns} scope="rowgroup" tabIndex={-1} data-group-header className="px-4 py-2 text-left text-sm font-semibold focus:outline-none">
          {title}
        </th>
      </tr>
      {children}
    </tbody>
  )
}
