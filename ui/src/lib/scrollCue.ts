import { useEffect, useState, type RefObject } from 'react'

/** Which edges of a sideways-scrolling row hide more content. */
export function hiddenEdges(scrollLeft: number, clientWidth: number, scrollWidth: number): { start: boolean; end: boolean } {
  return { start: scrollLeft > 1, end: scrollLeft + clientWidth < scrollWidth - 1 }
}

/**
 * A fade over each edge that has more chips or tabs past it, so a phone shows
 * that the row scrolls. The fade is a mask, so nothing extra is focusable and
 * keyboard focus still scrolls the row as usual.
 */
export function scrollCueClass({ start, end }: { start: boolean; end: boolean }): string {
  if (start && end) return '[mask-image:linear-gradient(to_right,transparent,black_2.5rem,black_calc(100%-2.5rem),transparent)]'
  if (end) return '[mask-image:linear-gradient(to_right,black_calc(100%-2.5rem),transparent)]'
  if (start) return '[mask-image:linear-gradient(to_right,transparent,black_2.5rem)]'

  return ''
}

export function useScrollCue(ref: RefObject<HTMLElement | null>) {
  const [edges, setEdges] = useState({ start: false, end: false })

  useEffect(() => {
    const el = ref.current
    if (!el) return

    const measure = () => {
      const next = hiddenEdges(el.scrollLeft, el.clientWidth, el.scrollWidth)
      setEdges((prev) => (prev.start === next.start && prev.end === next.end ? prev : next))
    }
    measure()
    el.addEventListener('scroll', measure, { passive: true })
    const ro = new ResizeObserver(measure)
    ro.observe(el)

    return () => {
      el.removeEventListener('scroll', measure)
      ro.disconnect()
    }
  }, [ref])

  return scrollCueClass(edges)
}
