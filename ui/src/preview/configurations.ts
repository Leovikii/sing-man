import type { ConfigurationPreview, Host } from '../ui/types'

function sample(filename: string, inbound: object): ConfigurationPreview {
  const config = {
    log: { level: 'info', timestamp: true },
    inbounds: [inbound],
    outbounds: [{ type: 'direct', tag: 'direct' }],
    route: { auto_detect_interface: true, final: 'direct' },
  }
  return { filename, content: JSON.stringify(config, null, 2), sample: true }
}

const router = sample('router.json', {
  type: 'tun', tag: 'tun-in', address: ['172.19.0.1/30'], auto_route: true,
})
const desktop = {
  Home: sample('home.json', { type: 'mixed', tag: 'mixed-in', listen: '127.0.0.1', listen_port: 2080 }),
  Travel: sample('travel.json', { type: 'mixed', tag: 'travel-in', listen: '127.0.0.1', listen_port: 2081 }),
}

export const profiles = Object.keys(desktop)

export function previewConfiguration(host: Host, profile: string): ConfigurationPreview {
  if (host === 'web') return router
  return profile === 'Travel' ? desktop.Travel : desktop.Home
}
