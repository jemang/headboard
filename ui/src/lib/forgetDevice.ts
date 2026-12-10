import type { QueryClient } from '@tanstack/react-query'

/**
 * After a device is removed: drop its own queries instead of refetching them
 * into 404s (the drawer's detail and rules), and reload the device list.
 */
export function forgetDevice(qc: QueryClient, id: number) {
  for (const queryKey of [['device', id], ['device-rules', id]]) {
    void qc.cancelQueries({ queryKey })
    qc.removeQueries({ queryKey })
  }
  void qc.invalidateQueries({ queryKey: ['devices'] })
}
