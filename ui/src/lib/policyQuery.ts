import { api, ApiError } from './api'

/** GET /api/policy needs manage:policy (internal/api/policy.go). */
export function canReadPolicy(capabilities: string[]) {
  return capabilities.includes('manage:policy')
}

/** One retry for a network hiccup; none for an answer that will not change. */
export function retryUnlessDenied(failures: number, error: Error) {
  if (error instanceof ApiError && (error.status === 401 || error.status === 403)) return false

  return failures < 1
}

/**
 * The policy query, only for roles that may read it: a member, auditor or
 * device manager would otherwise ask again on every live update and get 403
 * each time (#93). Pages that use it treat "no policy" as "no tag list".
 */
export function policyQuery(capabilities: string[]) {
  return {
    queryKey: ['policy'],
    queryFn: api.policy,
    enabled: canReadPolicy(capabilities),
    retry: retryUnlessDenied,
  }
}
