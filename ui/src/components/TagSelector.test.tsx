import { describe, expect, it } from 'vitest'
import { renderToStaticMarkup } from 'react-dom/server'
import { TagSelector } from './TagSelector'

describe('TagSelector', () => {
  it('renders selected saved tags as removable chips with the policy-style picker', () => {
    const markup = renderToStaticMarkup(
      <TagSelector tags={['tag:ci', 'tag:prod']} value={['tag:prod']} onChange={() => {}} />,
    )

    expect(markup).toContain('Remove tag:prod')
    expect(markup).toContain('<input')
    expect(markup).toContain('Find tags declared in tag owners')
    expect(markup).not.toContain('<select')
  })

  it('explains how to make a tag available when no tag owners are saved', () => {
    const markup = renderToStaticMarkup(<TagSelector tags={[]} value={[]} onChange={() => {}} />)

    expect(markup).toContain('Define and save a tag owner in Access control before registering a tagged server.')
  })

  it('accepts copy for picking people instead of tags', () => {
    const markup = renderToStaticMarkup(
      <TagSelector
        tags={['alice']}
        value={[]}
        onChange={() => {}}
        placeholder="Find a person…"
        searchLabel="Find Headscale users"
        emptyHint="Create a Headscale user first."
      />,
    )
    expect(markup).toContain('Find a person…')
    expect(markup).toContain('Find Headscale users')
  })
})

describe('TagSelector target size', () => {
  // Retest 1 item 25: the search input was 20px tall at 768px
  it('keeps the search input and remove buttons at least 24px to tap', () => {
    const html = renderToStaticMarkup(<TagSelector tags={['tag:prod']} value={['tag:prod']} onChange={() => {}} searchLabel="Find tags" />)
    expect(html).toMatch(/<input[^>]*class="[^"]*min-h-6/)
    // Retest 2 item 30: the remove button itself measured 12 x 12
    expect(html).toMatch(/<button[^>]*aria-label="Remove tag:prod"[^>]*class="[^"]*\bsize-6\b/)
  })
})
