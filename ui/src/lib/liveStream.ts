/**
 * Keeps the live-update stream open only while the page is on screen.
 *
 * Over plain HTTP/1.1 a browser allows six connections per host, and every
 * open EventSource holds one. Chrome keeps up to six previous pages in its
 * back/forward cache with their streams still open, and background tabs keep
 * theirs too, so after a handful of direct page loads the next page's requests
 * (even its script) queued forever: a blank page or "Loading…" with no error.
 * Closing on pagehide/hidden and reopening on show frees the connection; the
 * caller refetches on reopen, so nothing missed while hidden stays stale.
 */
export interface LiveStreamDeps {
  open: () => { close: () => void }
  onReopen: () => void
  doc: Pick<Document, 'visibilityState' | 'addEventListener' | 'removeEventListener'>
  win: Pick<Window, 'addEventListener' | 'removeEventListener'>
}

export function liveStream({ open, onReopen, doc, win }: LiveStreamDeps): () => void {
  let source: { close: () => void } | null = null

  const start = (reopen: boolean) => {
    if (source || doc.visibilityState === 'hidden') return
    source = open()
    if (reopen) onReopen()
  }
  const stop = () => {
    source?.close()
    source = null
  }
  const onVisibility = () => (doc.visibilityState === 'hidden' ? stop() : start(true))
  const onShow = () => start(true)

  start(false)
  doc.addEventListener('visibilitychange', onVisibility)
  win.addEventListener('pagehide', stop)
  win.addEventListener('pageshow', onShow)

  return () => {
    stop()
    doc.removeEventListener('visibilitychange', onVisibility)
    win.removeEventListener('pagehide', stop)
    win.removeEventListener('pageshow', onShow)
  }
}
