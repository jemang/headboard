import { describe, expect, it } from 'vitest'
import { renderToStaticMarkup } from 'react-dom/server'
import { reauthMismatched, REAUTH_MISMATCH } from './reauth'
import { ReauthMismatchNote } from '../components/ReauthMismatchNote'

describe('a refused re-confirmation', () => {
  it('is read from ?reauth=mismatch only', () => {
    expect(reauthMismatched('?tab=security&reauth=mismatch')).toBe(true)
    expect(reauthMismatched('?reauth=1')).toBe(false)
    expect(reauthMismatched('')).toBe(false)
  })

  it('says what happened and what to do', () => {
    expect(renderToStaticMarkup(<ReauthMismatchNote search="?reauth=mismatch" />)).toContain(REAUTH_MISMATCH)
    expect(renderToStaticMarkup(<ReauthMismatchNote search="?tab=security" />)).toBe('')
  })
})
