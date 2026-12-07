import { ChevronRight } from 'lucide-react'
import type { NeedItem } from '../lib/needs'
import { Link } from '../lib/router'

/**
 * Everything waiting on a person. Renders nothing at all when nothing waits.
 * The dashboard also uses it, titled "Headscale", for connection notices that
 * nobody can act on, so they do not read as work waiting on someone.
 */
export function NeedsList({ items, title = 'Waiting on you', id = 'needs', label = 'Needs you' }: { items: NeedItem[]; title?: string; id?: string; label?: string }) {
  if (items.length === 0) return null

  return (
    <section id={id} aria-label={label} className="scroll-mt-24 overflow-hidden rounded-xl border border-attention/35 bg-attention/5">
      <h2 className="px-4 pb-1 pt-3 text-sm font-semibold text-warn">{title}</h2>
      <ul>
        {items.map((i) => {
          const body = (
            <>
              <span aria-hidden className="mt-1.5 size-2 shrink-0 rounded-full bg-attention" />
              <span className="min-w-0 flex-1">
                <span className="block break-words font-medium">{i.label}</span>
                <span className="block truncate text-sm text-muted-foreground">{i.detail}</span>
              </span>
            </>
          )

          return (
            <li key={i.id} className="border-t border-attention/20">
              {i.to ? (
                <Link to={i.to} className="flex min-h-14 items-start gap-3 px-4 py-2.5 transition-colors hover:bg-attention/10">
                  {body}
                  <ChevronRight aria-hidden className="mt-0.5 size-4 shrink-0 self-center text-muted-foreground" strokeWidth={1.5} />
                </Link>
              ) : (
                <div className="flex items-start gap-3 px-4 py-2.5">{body}</div>
              )}
            </li>
          )
        })}
      </ul>
    </section>
  )
}
