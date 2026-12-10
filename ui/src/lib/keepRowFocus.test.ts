import { describe, expect, it } from 'vitest'
import { focusedRow, restoreRowFocus, type FocusNode } from './keepRowFocus'

// A tiny DOM: elements with a parent, attributes and a focus flag, enough to
// unmount a row and mount it again under the other group, as React does when
// a live update moves it from Online to Offline.
class El implements FocusNode {
  parent: El | null = null
  children: El[] = []
  private attrs: Record<string, string>
  private doc?: Doc
  constructor(attrs: Record<string, string> = {}, doc?: Doc) {
    this.attrs = attrs
    this.doc = doc
  }
  get isConnected(): boolean { return this.attrs.root === '1' || (this.parent?.isConnected ?? false) }
  getAttribute(name: string) { return this.attrs[name] ?? null }
  focus() { if (this.doc) this.doc.active = this }
  append(child: El) { child.parent = this; this.children.push(child); return child }
  remove() {
    if (!this.parent) return
    this.parent.children = this.parent.children.filter((c) => c !== this)
    this.parent = null
    // The focus fixup rule: focus falls to the body, with no blur event.
    if (this.doc && (this.doc.active === this || this.doc.active?.inside(this))) this.doc.active = this.doc.body
  }
  inside(other: El): boolean { return this.parent === other || (this.parent?.inside(other) ?? false) }
  closest(selector: string): El | null {
    const name = selector.slice(1, -1)
    return name in this.attrs ? this : (this.parent?.closest(selector) ?? null)
  }
  all(): El[] { return this.children.flatMap((c) => [c, ...c.all()]) }
  querySelectorAll(selector: string) { return this.all().filter((e) => e.closest(selector) === e) }
  querySelector(selector: string) { return this.querySelectorAll(selector)[0] ?? null }
}

class Doc {
  body = new El({ root: '1' })
  active: El = this.body
}

function board(scope = 's1') {
  const doc = new Doc()
  const box = doc.body.append(new El({ 'data-focus-scope': scope }, doc))
  const online = box.append(new El({ 'data-group': 'online' }, doc))
  const onlineHeader = online.append(new El({ 'data-group-header': '' }, doc))
  const offline = box.append(new El({ 'data-group': 'offline' }, doc))
  const offlineHeader = offline.append(new El({ 'data-group-header': '' }, doc))
  const row = online.append(new El({ 'data-row-key': '7' }, doc))
  const cell = row.append(new El({}, doc))
  const offlineRow = offline.append(new El({ 'data-row-key': '9' }, doc))
  return { doc, box, online, offline, onlineHeader, offlineHeader, row, cell, offlineRow }
}

describe('keeping focus on a row that moves group (#86, #90)', () => {
  it('follows the row when it is unmounted and mounted again under the other group', () => {
    const { doc, box, offline, row } = board()
    row.focus()

    const before = focusedRow(doc.active, 's1') // read while rendering
    row.remove() // the commit: old row out, focus falls to the body
    const moved = offline.append(new El({ 'data-row-key': '7' }, doc))
    expect(doc.active).toBe(doc.body)

    expect(restoreRowFocus(box, before, doc.active, doc.body)).toBe('row')
    expect(doc.active).toBe(moved)
  })

  it('counts focus on something inside the row as the row', () => {
    const { doc, cell } = board()
    cell.focus()
    expect(focusedRow(doc.active, 's1')).toEqual({ key: '7', group: 'online' })
  })

  it('falls back to the header of the row\'s own group when the row is gone (#96)', () => {
    const { doc, box, offlineHeader, offlineRow } = board()
    offlineRow.focus()
    const before = focusedRow(doc.active, 's1')
    expect(before).toEqual({ key: '9', group: 'offline' })
    offlineRow.remove() // deleted while in Offline

    expect(restoreRowFocus(box, before, doc.active, doc.body)).toBe('group-header')
    expect(doc.active).toBe(offlineHeader)
  })

  it('falls back to the Online header for a deleted Online row', () => {
    const { doc, box, onlineHeader, row } = board()
    row.focus()
    const before = focusedRow(doc.active, 's1')
    row.remove()

    expect(restoreRowFocus(box, before, doc.active, doc.body)).toBe('group-header')
    expect(doc.active).toBe(onlineHeader)
  })

  it('falls back to the first header when the row\'s group is gone too (#96)', () => {
    const { doc, box, offline, onlineHeader, offlineRow } = board()
    offlineRow.focus()
    const before = focusedRow(doc.active, 's1')
    offline.remove() // its last row went, and a filter hides the empty group

    expect(restoreRowFocus(box, before, doc.active, doc.body)).toBe('header')
    expect(doc.active).toBe(onlineHeader)
  })

  it('falls back to the first header when the row sat in no named group', () => {
    const { doc, box, onlineHeader } = board()
    expect(restoreRowFocus(box, { key: '42', group: null }, doc.body, doc.body)).toBe('header')
    expect(doc.active).toBe(onlineHeader)
  })

  it('leaves focus alone when the person moved it elsewhere', () => {
    const { doc, box, row } = board()
    const search = doc.body.append(new El({}, doc))
    row.focus()
    const before = focusedRow(doc.active, 's1')
    search.focus()

    expect(restoreRowFocus(box, before, doc.active, doc.body)).toBe('none')
    expect(doc.active).toBe(search)
  })

  it('ignores a row of another board', () => {
    const { doc, row } = board('other')
    row.focus()
    expect(focusedRow(doc.active, 's1')).toBeNull()
  })

  it('does nothing when no row had focus', () => {
    const { doc, box } = board()
    expect(restoreRowFocus(box, null, doc.body, doc.body)).toBe('none')
    expect(doc.active).toBe(doc.body)
  })
})
