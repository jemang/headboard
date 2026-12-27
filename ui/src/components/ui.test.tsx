import { describe, expect, it } from 'vitest'
import { renderToStaticMarkup } from 'react-dom/server'
import { Laptop } from 'lucide-react'
import { Button, Drawer, Mono, Status, FormField, Input, Menu, Modal, Select } from './ui'

describe('Button', () => {
  it('outlines the danger variant instead of filling it', () => {
    const html = renderToStaticMarkup(<Button variant="danger">Revoke</Button>)
    expect(html).toContain('border-danger')
    expect(html).not.toContain('bg-danger ')
  })

  it('fills only danger-solid', () => {
    expect(renderToStaticMarkup(<Button variant="danger-solid">Delete</Button>)).toContain('bg-danger')
  })

  it('shares the control height: 44px on a phone (Thumb Floor), 36px on desktop', () => {
    const html = renderToStaticMarkup(<Button>Go</Button>)
    expect(html).toContain('h-11')
    expect(html).toContain('md:h-9')
  })
})

describe('Status', () => {
  it('lets a long label wrap', () => {
    const html = renderToStaticMarkup(<Status ok={false} warn label="not linked to a Headscale user — an admin has to link it" />)
    expect(html).not.toContain('whitespace-nowrap')
  })
})

describe('Drawer', () => {
  it('leads the header with the icon of what the sheet is about', () => {
    const html = renderToStaticMarkup(<Drawer open onClose={() => {}} title="web-1" icon={Laptop}>body</Drawer>)
    expect(html).toMatch(/<header[^>]*>.*lucide-laptop.*<h2/s)
  })

  it('keeps a plain header when no icon is given', () => {
    const html = renderToStaticMarkup(<Drawer open onClose={() => {}} title="web-1">body</Drawer>)
    expect(html).not.toContain('lucide-laptop')
  })
})

describe('Mono copy button', () => {
  // Run 2 item 16: copy-IP buttons were 16px tall at 768px
  it('is at least 24px in both directions to tap', () => {
    const html = renderToStaticMarkup(<Mono value="100.64.0.1" />)
    expect(html).toContain('min-h-6')
    expect(html).toContain('min-w-6')
  })
})

describe('Modal', () => {
  it('is a labelled dialog with its footer buttons', () => {
    const markup = renderToStaticMarkup(
      <Modal open onClose={() => {}} title="New user" description="A user owns devices." footer={<Button>Cancel</Button>}>
        <Input value="" onChange={() => {}} />
      </Modal>,
    )
    expect(markup).toContain('role="dialog"')
    expect(markup).toMatch(/aria-labelledby="([^"]+)"[\s\S]*<h2 id="\1"[^>]*>New user<\/h2>/)
    expect(markup).toContain('A user owns devices.')
    expect(markup).toContain('aria-label="Close"')
  })

  // A secret shown once must not vanish on a stray Escape or backdrop press.
  it('offers no Close button when it is not dismissible', () => {
    const markup = renderToStaticMarkup(
      <Modal open dismissible={false} onClose={() => {}} title="Copy the API key now" footer={<Button>I&apos;ve copied it</Button>}>
        <code>hskey</code>
      </Modal>,
    )
    expect(markup).not.toContain('title="Close"')
    expect(markup).toContain('I&#x27;ve copied it')
  })

  it('wraps body and footer in one form when it submits', () => {
    const markup = renderToStaticMarkup(
      <Modal open onClose={() => {}} onSubmit={() => {}} title="Rename" footer={<Button type="submit">Rename</Button>}>
        <Input value="x" onChange={() => {}} />
      </Modal>,
    )
    expect(markup).toMatch(/<form[\s\S]*<input[\s\S]*type="submit"[\s\S]*<\/form>/)
  })

  it('renders nothing while closed', () => {
    expect(renderToStaticMarkup(<Modal open={false} onClose={() => {}} title="x">y</Modal>)).toBe('')
  })
})

describe('Select', () => {
  it('shares the control height and hides the browser arrow under its own chevron', () => {
    const markup = renderToStaticMarkup(
      <Select aria-label="Role" value="admin" onChange={() => {}}>
        <option value="admin">admin</option>
      </Select>,
    )
    expect(markup).toMatch(/<select[^>]*aria-label="Role"/)
    expect(markup).toContain('appearance-none')
    expect(markup).toContain('h-11')
    expect(markup).toContain('md:h-9')
    expect(markup).toContain('<svg')
  })
})

describe('Menu', () => {
  it('names an icon-only trigger and keeps the list closed until asked', () => {
    const markup = renderToStaticMarkup(<Menu label="Actions for pve1" items={[{ label: 'Revoke agent', onSelect: () => {}, danger: true }]} />)
    expect(markup).toContain('aria-label="Actions for pve1"')
    expect(markup).toContain('aria-haspopup="menu"')
    expect(markup).toContain('aria-expanded="false"')
    expect(markup).not.toContain('Revoke agent')
  })

  it('shows its label on a text trigger', () => {
    const markup = renderToStaticMarkup(<Menu label="More actions for web-1" text="More" items={[]} />)
    expect(markup).toContain('>More<')
    expect(markup).toContain('h-11')
  })
})

describe('FormField', () => {
  it('shows the hint and the error together, the error announced', () => {
    const markup = renderToStaticMarkup(
      <FormField label="User name" hint="Lower case." error="Spaces are not allowed.">
        <Input value="a b" onChange={() => {}} invalid />
      </FormField>,
    )
    expect(markup).toContain('Lower case.')
    expect(markup).toMatch(/role="alert"[^>]*>Spaces are not allowed\./)
    expect(markup.startsWith('<label')).toBe(true)
  })
})
