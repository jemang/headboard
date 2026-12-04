import { describe, expect, it } from 'vitest'
import { countdown, eraseDigit, pinProblem, pinSetupStatus, typeDigit, weakPin } from './sudo'

describe('pinProblem', () => {
  it('asks for six digits, the same twice, not an obvious one', () => {
    expect(pinProblem('12a', '')).toBe('Six digits, numbers only.')
    expect(pinProblem('246813', '246812')).toBe('The two PINs do not match.')
    expect(pinProblem('111111', '111111')).toMatch(/^Too easy to guess/)
    expect(pinProblem('654321', '654321')).toMatch(/^Too easy to guess/)
    expect(pinProblem('246813', '246813')).toBeNull()
  })

  it('says nothing about an empty confirm while the first PIN is still being typed', () => {
    expect(pinProblem('', '')).toBeNull()
  })
})

// Deliberately light, as the user asked: only repeats and straight runs.
describe('weakPin', () => {
  it('refuses one repeated digit and straight runs', () => {
    for (const pin of ['000000', '111111', '123456', '654321', '987654', '345678']) expect(weakPin(pin), pin).toBe(true)
  })

  it('accepts everything else', () => {
    for (const pin of ['111222', '121212', '123123', '112233', '246813', '482915']) expect(weakPin(pin), pin).toBe(false)
  })

  it('says exactly what it refuses', () => {
    expect(pinProblem('000000', '000000')).toBe('Too easy to guess: one digit repeated (000000) or a straight run (123456, 654321) is not allowed.')
    expect(pinProblem('111222', '111222')).toBeNull()
  })
})

describe('pinSetupStatus', () => {
  it('names a mismatch as soon as the second row differs', () => {
    expect(pinSetupStatus('246813', '25').problem).toBe('The two PINs do not match.')
    expect(pinSetupStatus('246813', '246812').problem).toBe('The two PINs do not match.')
    expect(pinSetupStatus('246813', '246').problem).toBeNull()
  })

  it('says a PIN is too short or too easy', () => {
    expect(pinSetupStatus('2468', '').hint).toBe('The PIN is 6 digits: 4 entered.')
    expect(pinSetupStatus('2468', '246813').problem).toBe('The new PIN has 4 of 6 digits.')
    expect(pinSetupStatus('123456', '').problem).toMatch(/Too easy to guess/)
  })

  it('names the missing password and is quiet once everything is ready', () => {
    expect(pinSetupStatus('246813', '246813', true).hint).toBe('Enter your password to save the PIN.')
    expect(pinSetupStatus('246813', '246813')).toEqual({ problem: null, hint: null })
    expect(pinSetupStatus('', '')).toEqual({ problem: null, hint: null })
  })
})

describe('countdown', () => {
  const now = new Date('2026-10-12T10:00:00Z')
  it('shows minutes and seconds left, and nothing once over', () => {
    expect(countdown('2026-10-12T10:04:12Z', now)).toBe('4:12')
    expect(countdown('2026-10-12T10:00:05Z', now)).toBe('0:05')
    expect(countdown('2026-10-12T09:59:00Z', now)).toBeNull()
  })
})

describe('typeDigit', () => {
  it('fills the box typed in and moves on', () => {
    expect(typeDigit('12', 2, '3')).toEqual({ pin: '123', focus: 3 })
  })

  it('takes a pasted code across every box', () => {
    expect(typeDigit('', 0, '246813')).toEqual({ pin: '246813', focus: 5 })
    expect(typeDigit('', 0, '24 68-13')).toEqual({ pin: '246813', focus: 5 })
  })

  it('replaces a digit in the middle without shifting the rest', () => {
    expect(typeDigit('246813', 2, '9')).toEqual({ pin: '249813', focus: 3 })
  })

  it('ignores what is not a digit', () => {
    expect(typeDigit('24', 2, 'a')).toEqual({ pin: '24', focus: 2 })
  })
})

describe('eraseDigit', () => {
  it('clears this box, or the one before when this one is empty', () => {
    expect(eraseDigit('246', 2)).toEqual({ pin: '24', focus: 2 })
    expect(eraseDigit('24', 2)).toEqual({ pin: '2', focus: 1 })
    expect(eraseDigit('', 0)).toEqual({ pin: '', focus: 0 })
  })
})
