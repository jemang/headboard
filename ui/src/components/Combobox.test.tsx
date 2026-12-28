import { describe, expect, it } from 'vitest'
import { renderToStaticMarkup } from 'react-dom/server'
import { Combobox } from './Combobox'

const options = [
  { value: '', label: '— not linked —' },
  { value: '7', label: 'alice@example.com (admin)' },
]

describe('Combobox', () => {
  it('shows the chosen option and stays closed until asked', () => {
    const html = renderToStaticMarkup(<Combobox aria-label="Linked Headboard account" value="7" onChange={() => {}} options={options} />)

    expect(html).toContain('alice@example.com (admin)')
    expect(html).toContain('aria-label="Linked Headboard account: alice@example.com (admin)"')
    expect(html).toContain('aria-haspopup="listbox"')
    expect(html).toContain('aria-expanded="false"')
    // Closed: no list and no other option in the page.
    expect(html).not.toContain('role="listbox"')
    expect(html).not.toContain('not linked')
  })

  it('shows the empty choice when nothing is chosen', () => {
    const html = renderToStaticMarkup(<Combobox aria-label="Linked Headboard account" value="" onChange={() => {}} options={options} />)

    expect(html).toContain('— not linked —')
  })

  it('can be switched off', () => {
    const html = renderToStaticMarkup(<Combobox aria-label="Owner" value="7" onChange={() => {}} options={options} disabled />)

    expect(html).toMatch(/<button[^>]*disabled=""/)
  })
})
