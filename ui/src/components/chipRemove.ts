/**
 * The × button inside a chip (tags, people). The box itself is 24px, the
 * WCAG 2.2 minimum, so a measurement of the button reads 24 x 24; negative
 * margins keep the chip at its 12px-icon size, so it does not look heavier.
 * On a phone a pseudo-element widens the touch area to 44px.
 */
export const CHIP_REMOVE =
  'relative -my-1.5 -ml-1 -mr-1.5 inline-grid size-6 shrink-0 place-items-center rounded opacity-60 hover:opacity-100 focus-visible:opacity-100 after:absolute after:-inset-2.5 md:after:hidden'
