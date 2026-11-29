import type { ConfigurationPreview } from '../ui/types'
import type { ConfigurationFixture } from './model'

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
const samples = {
  Home: sample('home.json', { type: 'mixed', tag: 'mixed-in', listen: '127.0.0.1', listen_port: 2080 }),
  Travel: sample('travel.json', { type: 'mixed', tag: 'travel-in', listen: '127.0.0.1', listen_port: 2081 }),
}

export const profiles = Object.keys(samples)

export function previewConfiguration(configuration: ConfigurationFixture, profile: string): ConfigurationPreview {
  if (configuration === 'openwrt' && profile === 'Home') return router
  return profile === 'Travel' ? samples.Travel : samples.Home
}
