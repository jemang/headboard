import { Component, type ErrorInfo, type ReactNode } from 'react'

/**
 * The last line of defence: a render error anywhere unmounts the whole React
 * tree, which used to leave an empty page with nothing to say why. This keeps
 * a visible message and a way out. Plain markup and inline-safe classes only,
 * so it still renders when the app's own components are what broke.
 */
export class ErrorBoundary extends Component<{ children: ReactNode }, { error: Error | null }> {
  state: { error: Error | null } = { error: null }

  static getDerivedStateFromError(error: unknown) {
    return { error: error instanceof Error ? error : new Error(String(error)) }
  }

  componentDidCatch(error: unknown, info: ErrorInfo) {
    // Kept in the console for a bug report; the page shows a plain sentence,
    // with the message only under a collapsed "Technical details".
    console.error('Headboard crashed while rendering', error, info.componentStack)
  }

  render() {
    if (!this.state.error) return this.props.children

    return <CrashScreen error={this.state.error} />
  }
}

export function CrashScreen({ error }: { error: Error }) {
  return (
    <main role="alert" className="grid min-h-dvh place-items-center p-6">
      <section className="w-full max-w-md space-y-4 rounded-xl border border-border bg-surface-1 p-6">
        <h1 className="text-display font-semibold">Headboard hit an error</h1>
        <p className="text-sm text-muted-foreground">
          Something went wrong on this page. Reload it; if it keeps happening, tell an admin. Nothing you saved is lost.
        </p>
        {/* Closed by default: the raw message means nothing to most people,
            but an admin asked to look can open it. The console has the stack. */}
        <details className="text-xs text-muted-foreground">
          <summary className="cursor-pointer py-1">Technical details</summary>
          <pre className="mt-2 max-h-40 overflow-auto whitespace-pre-wrap rounded-md bg-surface-2 p-3 font-mono">{error.message || error.name}</pre>
        </details>
        <button
          type="button"
          onClick={() => window.location.reload()}
          className="h-10 rounded-lg bg-accent-700 px-4 text-sm font-semibold text-white hover:bg-accent-600"
        >
          Reload
        </button>
      </section>
    </main>
  )
}
