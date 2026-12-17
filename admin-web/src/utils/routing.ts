import type { Binding } from '@/types'

type Route = Pick<Binding, 'id' | 'priority' | 'channel_priority' | 'weight' | 'enabled' | 'channel_enabled' | 'supplier_status'>

// Only routes in the highest eligible (binding, channel) tier share new tasks.
export function trafficShares(routes: Route[]): Map<string, number> {
  const eligible = routes.filter(r => r.enabled && r.channel_enabled && r.supplier_status === 'active')
  const priority = Math.max(...eligible.map(r => r.priority))
  const tier = eligible.filter(r => r.priority === priority)
  const channelPriority = Math.max(...tier.map(r => r.channel_priority))
  const active = tier.filter(r => r.channel_priority === channelPriority)
  const total = active.reduce((sum, r) => sum + r.weight, 0)
  const shares = new Map(eligible.map(r => [r.id, 0]))
  for (const route of active) shares.set(route.id, route.weight / total)
  return shares
}

export function trafficLabel(share: number): string {
  if (!share) return 'Standby'
  if (share < 0.0001) return '<0.01% expected'
  if (share > 0.9999 && share < 1) return '>99.99% expected'
  return share.toLocaleString('en-US', { style: 'percent', maximumFractionDigits: 2 }) + ' expected'
}
