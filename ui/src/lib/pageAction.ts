import { useEffect, useRef } from 'react'
import { useRouter } from './routerContext'

/**
 * A `?do=<action>` link (the ⌘K palette's "New user…") opens a page's dialog
 * once: the handler runs, then the parameter leaves the URL, so a reload or
 * Back does not reopen it. An action the role may not use is passed as
 * undefined and does nothing.
 */
export function usePageAction(actions: Record<string, (() => void) | undefined>) {
  const { path, search, navigate } = useRouter()
  const action = search.get('do')
  const handlers = useRef(actions)
  handlers.current = actions

  useEffect(() => {
    if (!action) return

    handlers.current[action]?.()
    navigate(path, { replace: true })
  }, [action, path, navigate])
}
