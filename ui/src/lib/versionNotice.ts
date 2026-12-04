/**
 * The words for a Headscale version that differs from the one Headboard was
 * built against. While the version probe has no answer the server version is
 * empty, and "This Headscale runs , but…" said nothing true; an unknown
 * version is named as unknown instead.
 */
export function versionNotice(health: { headscaleServerVersion?: string; headscaleVersion?: string; headscaleVersionMatch?: boolean }): { label: string; detail: string } | null {
  if (health.headscaleVersionMatch !== false) return null
  const built = health.headscaleVersion || 'its pinned version'
  const server = health.headscaleServerVersion?.trim()

  if (!server) {
    return {
      label: 'Headscale version unknown',
      detail: `Headboard could not read this Headscale's version yet, so it cannot confirm it matches ${built}, the engine it was built against. Effective rules may differ from what the server enforces.`,
    }
  }

  return {
    label: 'Headscale version mismatch',
    detail: `This Headscale runs ${server}, but Headboard was built against ${built}. Effective rules may not match what the server actually enforces.`,
  }
}
