import { describe, expect, it } from 'vitest'
import { renderToStaticMarkup } from 'react-dom/server'
import { ChipRadios } from './ChipRadios'
import { Tabs } from './Tabs'

// Retest (b): the Show filters were radios without radio keyboard behaviour
describe('ChipRadios', () => {
  it('is a radio group with one tab stop, on the checked chip', () => {
    const html = renderToStaticMarkup(
      <ChipRadios items={[{ id: '', label: 'All' }, { id: 'unread', label: 'Unread' }, { id: 'critical', label: 'Critical' }]} value="unread" onChange={() => {}} />,
    )
    expect(html).toContain('role="radiogroup" aria-label="Show"')
    expect(html.match(/tabindex="0"/g)).toHaveLength(1)
    expect(html.match(/tabindex="-1"/g)).toHaveLength(2)
    expect(html).toMatch(/aria-checked="true" tabindex="0"[^>]*>Unread</)
  })
})

// Retest (c): Access control and device tabs render one panel at a time
describe('Tabs with one mounted panel', () => {
  // Retest 1 item 24: the unselected tabs had no aria-controls and no panel
  it('points every tab at a panel; the unselected ones exist hidden and empty', () => {
    const html = renderToStaticMarkup(
      <Tabs items={[{ id: 'a', label: 'A' }, { id: 'b', label: 'B' }, { id: 'c', label: 'C' }]} value="b" onChange={() => {}} label="Sections" idBase="acl" panels="active" />,
    )
    expect(html).toContain('id="acl-tab-a" aria-controls="acl-panel-a" aria-selected="false"')
    expect(html).toContain('id="acl-tab-b" aria-controls="acl-panel-b" aria-selected="true"')
    expect(html).toContain('<div role="tabpanel" id="acl-panel-a" aria-labelledby="acl-tab-a" hidden=""></div>')
    expect(html).toContain('<div role="tabpanel" id="acl-panel-c" aria-labelledby="acl-tab-c" hidden=""></div>')
    // the selected panel is the page's own, so no placeholder duplicates its id
    expect(html).not.toContain('id="acl-panel-b"')
  })
})
