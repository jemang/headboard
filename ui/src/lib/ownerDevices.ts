import type { Device } from './api'

export function devicesForOwner(devices: Device[], ownerID: number) {
  return devices.filter((device) => device.ownerId === ownerID)
}

/**
 * The Devices board searched for one Headscale user's devices. The board
 * shows a device's owner as the user's email when it has one, else the name
 * (Headscale's display order), so search for the same string.
 */
export function ownerBoardHref(user: { name: string; email?: string }) {
  return `/devices?q=${encodeURIComponent(user.email || user.name)}`
}
