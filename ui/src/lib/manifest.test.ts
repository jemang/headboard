import { describe, expect, it } from 'vitest'
import raw from '../../public/manifest.json?raw'

interface Manifest {
  id?: string
  start_url: string
  scope: string
  icons: { src: string; sizes: string; purpose?: string }[]
  shortcuts?: { name: string; url: string }[]
  screenshots?: { src: string; sizes: string; form_factor?: string }[]
}

const manifest = JSON.parse(raw) as Manifest
// Every file under public/, so a renamed icon or screenshot fails here and not on a phone.
const files = new Set(Object.keys(import.meta.glob('../../public/**/*.png')).map((p) => p.replace('../../public/', '')))

describe('web app manifest', () => {
  it('has a fixed install identity', () => {
    // Without an id the install identity follows start_url, and changing it later would make a second app.
    expect(manifest.id).toBe('./')
  })

  it('keeps every URL relative, so a /manage deployment installs and opens under /manage', () => {
    for (const url of [manifest.id, manifest.start_url, manifest.scope, ...(manifest.shortcuts ?? []).map((s) => s.url)]) {
      expect(url).toMatch(/^\.\//)
    }
  })

  it('offers shortcuts to Devices, Activity and Account', () => {
    expect(manifest.shortcuts?.map((s) => s.url)).toEqual(['./devices', './activity', './account'])
  })

  it('has maskable icons at 192 and 512 and every icon exists', () => {
    const maskable = manifest.icons.filter((i) => i.purpose === 'maskable').map((i) => i.sizes)
    expect(maskable).toEqual(expect.arrayContaining(['192x192', '512x512']))
    for (const icon of manifest.icons) expect(files.has(icon.src)).toBe(true)
  })

  it('has a wide and a narrow screenshot for the richer install dialog, and both exist', () => {
    const shots = manifest.screenshots ?? []
    expect(shots.map((s) => s.form_factor).sort()).toEqual(['narrow', 'wide'])
    for (const s of shots) expect(files.has(s.src)).toBe(true)
  })
})
