import { describe, expect, it } from 'vitest'
import { renderToStaticMarkup } from 'react-dom/server'
import { StackedColumns } from './charts'

describe('StackedColumns', () => {
  // A table ignores the 1px size of sr-only and keeps its content width, so on
  // a phone the hidden table reached past the viewport and the page scrolled
  // sideways. A block wrapper takes the 1px size and clips the table.
  it('hides its data table inside a block wrapper, not on the table itself', () => {
    const html = renderToStaticMarkup(
      <StackedColumns
        label="Activity by day"
        max={4}
        series={[{ id: 'changes', label: 'Changes', color: 'var(--chart-1)' }]}
        columns={[{ tick: '27', title: '27 Dec', values: [3] }]}
      />,
    )

    expect(html).not.toContain('<table class="sr-only"')
    expect(html).toContain('<div class="sr-only"><table><caption>Activity by day</caption>')
  })
})
