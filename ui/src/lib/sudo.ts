const WEAK = 'Too easy to guess: one digit repeated (000000) or a straight run (123456, 654321) is not allowed.'

/**
 * The two PINs people pick first: one digit repeated and a straight run up or
 * down. Everything else is accepted. Mirrors weakPin in internal/api/sudo.go.
 */
export function weakPin(pin: string): boolean {
  const steps = [...pin].slice(1).map((c, i) => Number(c) - Number(pin[i]))

  return steps.every((d) => d === 0) || steps.every((d) => d === 1) || steps.every((d) => d === -1)
}

/** What is wrong with a new PIN and its confirmation, null when it can be sent. Mirrors the server. */
export function pinProblem(pin: string, confirm: string): string | null {
  if (pin === '' && confirm === '') return null
  if (!/^\d{6}$/.test(pin)) return 'Six digits, numbers only.'

  if (weakPin(pin)) return WEAK

  if (confirm !== pin) return 'The two PINs do not match.'

  return null
}

/**
 * Why Save PIN is not ready yet, so the disabled button always has its reason
 * beside it. `problem` is a mistake (shown as an error); `hint` is what is
 * still missing while typing (shown quietly). A mismatch is reported as soon
 * as a digit of the second row differs, not only once it is full.
 */
export function pinSetupStatus(pin: string, confirm: string, passwordMissing = false): { problem: string | null; hint: string | null } {
  const none = { problem: null, hint: null }
  if (pin === '' && confirm === '') return passwordMissing ? { problem: null, hint: 'Enter your password, then the PIN twice.' } : none

  if (pin.length === 6) {
    const p = pinProblem(pin, pin)
    if (p) return { problem: p, hint: null }
  }
  if (confirm.length === 6 && pin.length < 6) return { problem: `The new PIN has ${pin.length} of 6 digits.`, hint: null }
  if (confirm !== '' && confirm !== pin.slice(0, confirm.length)) return { problem: 'The two PINs do not match.', hint: null }
  if (pin.length < 6) return { problem: null, hint: `The PIN is 6 digits: ${pin.length} entered.` }
  if (confirm.length < 6) return { problem: null, hint: 'Enter the same PIN again in the second row.' }
  if (passwordMissing) return { problem: null, hint: 'Enter your password to save the PIN.' }

  return none
}

/** Time left on sudo as m:ss, null when it has ended. */
export function countdown(until: string, now = new Date()): string | null {
  const left = Math.floor((new Date(until).getTime() - now.getTime()) / 1000)
  if (left <= 0) return null

  return `${Math.floor(left / 60)}:${String(left % 60).padStart(2, '0')}`
}

/**
 * What a keystroke (or a paste) in box `index` of the six PIN boxes does. The
 * PIN stays one string with no gaps, so a digit lands at the first empty box
 * at most; a paste fills from there. Returns the box to focus next.
 */
export function typeDigit(pin: string, index: number, input: string): { pin: string; focus: number } {
  const digits = input.replace(/\D/g, '')
  if (digits === '') return { pin, focus: index }

  const start = Math.min(index, pin.length)
  const next = digits.length > 1 ? (pin.slice(0, start) + digits).slice(0, 6) : pin.slice(0, start) + digits + pin.slice(start + 1)

  return { pin: next.slice(0, 6), focus: Math.min(start + digits.length, 5) }
}

/** Backspace in box `index`: clear it, or step back when it is already empty. */
export function eraseDigit(pin: string, index: number): { pin: string; focus: number } {
  if (index < pin.length) return { pin: pin.slice(0, index) + pin.slice(index + 1), focus: index }
  if (pin === '') return { pin, focus: 0 }

  return { pin: pin.slice(0, -1), focus: pin.length - 1 }
}
