import { expect, it } from 'vitest'
import { trafficLabel, trafficShares } from './routing'

const a = { id: 'a', weight: 70, priority: 0, channel_priority: 0, enabled: true, channel_enabled: true, supplier_status: 'active' }
const b = { ...a, id: 'b', weight: 30 }

it('shows normalized shares and distinguishes inactive routes from standby', () => {
  expect([...trafficShares([a, b]).values()]).toEqual([0.7, 0.3])
  expect(trafficLabel(0.7)).toBe('70% expected')
  expect(trafficLabel(0)).toBe('Standby')
  for (const disabled of [{ enabled: false }, { channel_enabled: false }, { supplier_status: 'disabled' }]) {
    expect([...trafficShares([a, { ...b, ...disabled, priority: 5 }])]).toEqual([['a', 1]])
  }
})

it('applies binding priority before channel priority', () => {
  const primary = { ...a, channel_priority: 1 }
  expect([...trafficShares([primary, b]).values()]).toEqual([1, 0])
  expect([...trafficShares([primary, { ...b, priority: 1 }]).values()]).toEqual([0, 1])
})
