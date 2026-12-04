import { describe, expect, it } from 'vitest'
import { renderToStaticMarkup } from 'react-dom/server'
import { MAIN_ID, SkipLink } from './SkipLink'

describe('SkipLink', () => {
  it('targets the page and shows only when focused', () => {
    const html = renderToStaticMarkup(<SkipLink />)
    expect(html).toContain(`href="#${MAIN_ID}"`)
    expect(html).toContain('Skip to content')
    expect(html).toContain('sr-only focus:not-sr-only')
  })
})
