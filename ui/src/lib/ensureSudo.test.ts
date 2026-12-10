import { afterEach, describe, expect, it, vi } from 'vitest'
import { ensureSudo, setSudoPrompt, sudoActive } from './api'

afterEach(() => setSudoPrompt(null))

// #80: a dangerous action asks for the PIN before sending, not after a 403.
describe('ensureSudo', () => {
  it('goes ahead without a prompt while sudo is on', async () => {
    const prompt = vi.fn(async () => true)
    setSudoPrompt(prompt)
    await expect(ensureSudo(new Date(Date.now() + 60_000).toISOString())).resolves.toBe(true)
    expect(prompt).not.toHaveBeenCalled()
  })

  it('opens the prompt first when sudo is off, and reports a cancel', async () => {
    setSudoPrompt(async () => false)
    await expect(ensureSudo(undefined)).resolves.toBe(false)
    setSudoPrompt(async () => true)
    await expect(ensureSudo(new Date(Date.now() - 1000).toISOString())).resolves.toBe(true)
  })

  it('treats sudo about to end as off', () => {
    expect(sudoActive(new Date(Date.now() + 2000).toISOString())).toBe(false)
    expect(sudoActive(undefined)).toBe(false)
  })
})
