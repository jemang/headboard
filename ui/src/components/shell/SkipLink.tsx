/**
 * The first tab stop: jumps past the sidebar or top bar to the page. Hidden
 * until focused. It moves focus itself rather than following #main, because
 * the router reads the hash (Account opens a tab by it).
 */
export const MAIN_ID = 'main'

export function SkipLink() {
  return (
    <a
      href={`#${MAIN_ID}`}
      onClick={(e) => {
        e.preventDefault()
        document.getElementById(MAIN_ID)?.focus()
      }}
      className="sr-only focus:not-sr-only focus:fixed focus:left-3 focus:top-3 focus:z-[100] focus:rounded-lg focus:bg-surface-1 focus:px-4 focus:py-2.5 focus:text-sm focus:font-medium focus:text-foreground focus:shadow-raised focus:outline-2 focus:outline-accent-500"
    >
      Skip to content
    </a>
  )
}
