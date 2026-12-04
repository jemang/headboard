import { ApiError } from './api'
import { describeRule } from './ruleText'

export { describeRule }

/**
 * Turns the server's schema failure for one field into words about the value
 * that was entered: "too long: 70 characters, at most 63". Huma answers only
 * "validation failed" in its title, with the rule in errors[]; showing that
 * under the field beats a generic toast. Returns null when the error is not
 * about this field, so the caller can fall back to its usual message.
 */
export function fieldProblem(err: unknown, field: string, value: string): string | null {
  if (!(err instanceof ApiError)) return null
  const hit = err.fields.find((f) => f.field === field)
  if (!hit) return null

  return describeRule(hit.message, value)
}
