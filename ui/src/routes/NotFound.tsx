import { FileQuestion } from 'lucide-react'
import { Empty } from '../components/ui'
import { Link } from '../lib/router'

/** An address that is not a Headboard page. Said plainly, with a way back. */
export function NotFound({ path }: { path: string }) {
  return (
    <div className="space-y-6">
      <h1 className="text-display font-semibold lg:text-page">Page not found</h1>
      <Empty
        icon={FileQuestion}
        title="There is no page at this address"
        hint={
          <>
            <code className="break-all font-mono text-xs">{path}</code> is not a Headboard page. It may be an old link or a typo.
          </>
        }
        action={
          <Link to="/devices" className="inline-flex min-h-11 items-center rounded-lg bg-accent-700 px-3 text-sm font-medium text-white hover:bg-accent-600 md:min-h-9 dark:bg-accent-500 dark:text-slate-950 dark:hover:bg-accent-400">
            Go to Devices
          </Link>
        }
      />
    </div>
  )
}
