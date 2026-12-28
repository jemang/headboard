import { useState, type ReactNode } from 'react'
import { TriangleAlert } from 'lucide-react'
import { cn } from '../lib/cn'
import { Link } from '../lib/router'

/**
 * The dashboard's charts. Hand-drawn in HTML and SVG, like every other
 * control here (no chart library), so they take the theme's tokens, size with
 * their card, and stay small.
 *
 * Rules they share: marks are thin with a 2px surface gap between touching
 * ones; text is always in a text colour, never the series colour; every value
 * a hover shows is also in a legend, a label or the screen-reader table, so
 * nothing is hover-only.
 */

export interface Slice {
  id: string
  label: string
  value: number
  /** A CSS colour, usually a token: var(--ok), var(--chart-1). */
  color: string
  /** Where the legend row goes: the list this slice counts. */
  to?: string
}

/** A swatch shaped like the mark it keys: a small rounded square for bars and slices. */
function Swatch({ color }: { color: string }) {
  return <span aria-hidden className="size-2.5 shrink-0 rounded-[3px]" style={{ background: color }} />
}

/**
 * Shares of one whole as a ring, with the headline in the middle and a legend
 * that carries every count and percentage. Segments are separated by a gap in
 * the surface colour, not by a stroke.
 */
export function Donut({ slices, center, centerLabel, label }: { slices: Slice[]; center: ReactNode; centerLabel: string; label: string }) {
  const total = slices.reduce((n, s) => n + s.value, 0)
  const r = 54
  const c = 2 * Math.PI * r
  // 2px of surface between segments, only where there is more than one to separate.
  const gap = slices.filter((s) => s.value > 0).length > 1 ? 2.5 : 0
  let offset = 0

  return (
    <div className="flex flex-wrap items-center gap-x-6 gap-y-4">
      <div className="relative size-36 shrink-0">
        <svg viewBox="0 0 132 132" className="size-full -rotate-90" role="img" aria-label={label}>
          <circle cx="66" cy="66" r={r} fill="none" stroke="var(--chart-absent)" strokeOpacity={total === 0 ? 0.5 : 0} strokeWidth="14" />
          {total > 0 && slices.map((s) => {
            const len = (s.value / total) * c
            const dash = Math.max(len - gap, 0)
            const el = s.value > 0 && (
              <circle key={s.id} cx="66" cy="66" r={r} fill="none" stroke={s.color} strokeWidth="14" strokeDasharray={`${dash} ${c - dash}`} strokeDashoffset={-offset}>
                <title>{`${s.label}: ${s.value} of ${total}`}</title>
              </circle>
            )
            offset += len

            return el
          })}
        </svg>
        <div className="pointer-events-none absolute inset-0 grid place-content-center text-center">
          <span className="text-2xl font-semibold tabular-nums leading-7">{center}</span>
          <span className="text-xs text-muted-foreground">{centerLabel}</span>
        </div>
      </div>
      <ul className="min-w-40 flex-1 divide-y divide-border text-sm">
        {slices.map((s) => {
          const row = (
            <>
              <Swatch color={s.color} />
              <span className="min-w-0 flex-1 truncate">{s.label}</span>
              <span className="font-medium tabular-nums">{s.value}</span>
              <span className="w-10 text-right text-xs tabular-nums text-muted-foreground">{total > 0 ? `${Math.round((s.value / total) * 100)}%` : '—'}</span>
            </>
          )

          return (
            <li key={s.id}>
              {s.to ? (
                <Link to={s.to} className="flex min-h-11 items-center gap-2 rounded-md px-1 transition-colors hover:bg-surface-2 md:min-h-9">{row}</Link>
              ) : (
                <span className="flex min-h-11 items-center gap-2 px-1 md:min-h-9">{row}</span>
              )}
            </li>
          )
        })}
      </ul>
    </div>
  )
}

export interface Series {
  id: string
  label: string
  color: string
}

export interface Column {
  /** Shown on the axis. */
  tick: string
  /** Shown in the tooltip and read out: the full date. */
  title: string
  /** One value per series, in series order. */
  values: number[]
}

/**
 * Stacked columns over time: one column per day, one segment per series.
 * Hovering or focusing a column shows that day's numbers for every series;
 * the same numbers are in the table below it for screen readers.
 */
export function StackedColumns({ series, columns, max, label }: { series: Series[]; columns: Column[]; max: number; label: string }) {
  const [at, setAt] = useState<number | null>(null)
  const ticks = [max, max / 2, 0]
  const hovered = at === null ? null : columns[at]
  // Every other day is labelled; on a phone every fourth, so labels never touch.
  const last = columns.length - 1

  return (
    <figure className="space-y-3" aria-label={label}>
      <ul className="flex flex-wrap gap-x-4 gap-y-1 text-xs text-muted-foreground">
        {series.map((s) => (
          <li key={s.id} className="inline-flex items-center gap-1.5">
            <Swatch color={s.color} />
            {s.label}
          </li>
        ))}
      </ul>

      <div className="flex gap-2">
        <div aria-hidden className="flex h-40 w-6 shrink-0 flex-col justify-between text-right text-[0.6875rem] tabular-nums leading-none text-muted-foreground">
          {ticks.map((t) => <span key={t} className="-translate-y-1/2 last:translate-y-1/2">{t}</span>)}
        </div>

        <div className="min-w-0 flex-1">
          <div className="relative h-40" onPointerLeave={() => setAt(null)}>
            {/* Hairline grid, behind the marks. */}
            <div aria-hidden className="absolute inset-0 flex flex-col justify-between">
              <span className="border-t border-border" />
              <span className="border-t border-border" />
              <span className="border-t border-foreground/25" />
            </div>

            <div className="absolute inset-0 flex items-stretch">
              {columns.map((col, i) => {
                const total = col.values.reduce((n, v) => n + v, 0)

                return (
                  <button
                    key={col.title}
                    type="button"
                    aria-label={`${col.title}: ${series.map((s, k) => `${col.values[k]} ${s.label.toLowerCase()}`).join(', ')}`}
                    onPointerEnter={() => setAt(i)}
                    onFocus={() => setAt(i)}
                    onBlur={() => setAt(null)}
                    className={cn('group flex min-w-0 flex-1 cursor-default flex-col-reverse items-center gap-0.5 rounded-sm outline-none transition-colors focus-visible:bg-surface-2', at === i && 'bg-surface-2/70')}
                  >
                    {series.map((s, k) => {
                      const v = col.values[k]
                      if (v <= 0) return null
                      const top = col.values.slice(k + 1).every((x) => x <= 0)

                      return (
                        <span
                          key={s.id}
                          className={cn('block w-3/5 max-w-6 shrink-0', top && 'rounded-t-[4px]')}
                          // At least 2px, so one event on a busy scale is still a visible mark.
                          style={{ height: `max(2px, calc(${(v / max) * 100}% - ${total > v ? 2 : 0}px))`, background: s.color }}
                        />
                      )
                    })}
                  </button>
                )
              })}
            </div>

            {hovered && at !== null && (
              <div
                role="status"
                className="pointer-events-none absolute bottom-full z-10 mb-1 w-44 -translate-x-1/2 rounded-lg border border-border bg-surface-0 p-2 text-xs shadow-raised"
                style={{ left: `clamp(5.5rem, ${((at + 0.5) / columns.length) * 100}%, calc(100% - 5.5rem))` }}
              >
                <p className="mb-1 font-medium">{hovered.title}</p>
                <ul className="space-y-0.5">
                  {series.map((s, k) => (
                    <li key={s.id} className="flex items-center gap-1.5">
                      <span aria-hidden className="h-0.5 w-3 shrink-0 rounded-full" style={{ background: s.color }} />
                      <span className="font-semibold tabular-nums">{hovered.values[k]}</span>
                      <span className="text-muted-foreground">{s.label.toLowerCase()}</span>
                    </li>
                  ))}
                </ul>
              </div>
            )}
          </div>

          <div aria-hidden className="mt-1.5 flex text-[0.6875rem] tabular-nums text-muted-foreground">
            {columns.map((col, i) => (
              <span key={col.title} className={cn('min-w-0 flex-1 whitespace-nowrap text-center', (last - i) % 2 !== 0 && 'invisible', (last - i) % 4 !== 0 && 'max-sm:invisible')}>
                {col.tick}
              </span>
            ))}
          </div>
        </div>
      </div>

      {/* The wrapper is hidden, not the table: a table ignores the 1px size and would widen the page. */}
      <div className="sr-only">
        <table>
          <caption>{label}</caption>
          <thead>
            <tr>
              <th scope="col">Day</th>
              {series.map((s) => <th key={s.id} scope="col">{s.label}</th>)}
            </tr>
          </thead>
          <tbody>
            {columns.map((col) => (
              <tr key={col.title}>
                <th scope="row">{col.title}</th>
                {col.values.map((v, k) => <td key={series[k].id}>{v}</td>)}
              </tr>
            ))}
          </tbody>
        </table>
      </div>
    </figure>
  )
}

export interface BarRow {
  id: string
  label: string
  value: number
  /** Grey instead of the series hue: a bucket that is not a real category ("Not reported"). */
  muted?: boolean
  /** A problem with this row, shown as a warning icon with this text. */
  flag?: string
  to?: string
}

/**
 * Ranked horizontal bars in one hue: a name, a bar on a shared baseline and
 * the count at its tip. For comparing sizes, where a ring would make close
 * values hard to tell apart.
 */
export function BarList({ rows, color = 'var(--chart-1)', label, mono }: { rows: BarRow[]; color?: string; label: string; mono?: boolean }) {
  const max = Math.max(1, ...rows.map((r) => r.value))

  return (
    <ul aria-label={label} className="space-y-1 text-sm">
      {rows.map((r) => {
        const row = (
          <>
            <span className={cn('flex w-28 shrink-0 items-center gap-1.5 truncate', mono && !r.muted && 'font-mono text-xs', r.muted && 'text-muted-foreground')}>
              <span className="truncate">{r.label}</span>
              {r.flag && (
                <span role="img" aria-label={r.flag} title={r.flag} className="inline-flex shrink-0 text-warn">
                  <TriangleAlert aria-hidden className="size-3.5" strokeWidth={1.75} />
                </span>
              )}
            </span>
            <span className="flex min-w-0 flex-1 items-center gap-2">
              <span
                aria-hidden
                className="block h-3 shrink-0 rounded-r-[4px]"
                style={{ width: r.value === 0 ? 0 : `max(3px, ${(r.value / max) * 100}% - 2.25rem)`, background: r.muted ? 'var(--chart-absent)' : color }}
              />
              <span className="shrink-0 font-medium tabular-nums">{r.value}</span>
            </span>
          </>
        )

        return (
          <li key={r.id}>
            {r.to ? (
              <Link to={r.to} className="flex min-h-11 items-center gap-3 rounded-md px-1 transition-colors hover:bg-surface-2 md:min-h-8">{row}</Link>
            ) : (
              <span className="flex min-h-11 items-center gap-3 px-1 md:min-h-8">{row}</span>
            )}
          </li>
        )
      })}
    </ul>
  )
}
