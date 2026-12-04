import { describe, expect, it } from 'vitest'
import { renderToStaticMarkup } from 'react-dom/server'
import { CrashScreen, ErrorBoundary } from './ErrorBoundary'

describe('ErrorBoundary', () => {
  it('shows a visible error and a Reload button instead of a blank page', () => {
    const html = renderToStaticMarkup(<CrashScreen error={new Error('x is undefined')} />)
    expect(html).toContain('role="alert"')
    expect(html).toContain('Headboard hit an error')
    expect(html).toContain('Something went wrong on this page. Reload it; if it keeps happening, tell an admin.')
    expect(html).toContain('>Reload</button>')
  })

  // Retest 3 item 35: the raw JS message was shown to everyone
  it('keeps the raw message under a collapsed Technical details', () => {
    const html = renderToStaticMarkup(<CrashScreen error={new Error('x is undefined')} />)
    expect(html).toMatch(/<details(?![^>]*\bopen\b)[^>]*><summary[^>]*>Technical details<\/summary><pre[^>]*>x is undefined<\/pre><\/details>/)
    expect(html.indexOf('x is undefined')).toBeGreaterThan(html.indexOf('<details'))
  })

  it('switches to the crash screen when a child throws', () => {
    expect(ErrorBoundary.getDerivedStateFromError(new Error('boom')).error.message).toBe('boom')
    expect(ErrorBoundary.getDerivedStateFromError('text').error.message).toBe('text')
  })

  it('renders its children while nothing failed', () => {
    expect(renderToStaticMarkup(<ErrorBoundary><p>ok</p></ErrorBoundary>)).toBe('<p>ok</p>')
  })
})
