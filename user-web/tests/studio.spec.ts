import { afterEach, describe, expect, it, vi } from 'vitest'
import { createPinia } from 'pinia'
import { flushPromises, mount } from '@vue/test-utils'
import { createMemoryHistory, createRouter } from 'vue-router'
import ElementPlus from 'element-plus'
import * as icons from '@element-plus/icons-vue'
import Studio from '@/components/Studio.vue'
import TaskDetail from '@/views/app/TaskDetail.vue'
import { webApi } from '@/api'
import { useAuthStore } from '@/stores/auth'
import { useCatalogStore } from '@/stores/catalog'
import type { Task } from '@/types'

afterEach(() => {
  vi.restoreAllMocks()
  vi.useRealTimers()
  vi.unstubAllGlobals()
})

describe.each(['image', 'video'] as const)('%s creation', (mode) => {
  it('previews offline, submits online, polls and reuses the completed task', async () => {
    vi.stubGlobal('ResizeObserver', class { observe() {} unobserve() {} disconnect() {} })
    const pinia = createPinia()
    const auth = useAuthStore(pinia)
    auth.token = 'test'
    auth.wallet = { currency: 'USD', available_micros: 2000000, frozen_micros: 0 }
    vi.spyOn(auth, 'refreshWallet').mockResolvedValue()
    const router = createRouter({
      history: createMemoryHistory(),
      routes: [
        { path: '/app/create/:mode', component: Studio },
        { path: '/app/tasks/:id', component: TaskDetail },
        { path: '/:pathMatch(.*)*', component: { template: '<div />' } },
      ],
    })
    await router.push('/app/create/' + mode)
    const global = { plugins: [pinia, router, ElementPlus], components: { ...icons } }
    const catalog = useCatalogStore(pinia)
    const key = mode === 'image' ? 'count' : 'duration'
    const options = mode === 'image' ? ['1', '2'] : ['5', '10']
    catalog.setModels([{
      id: mode, slug: mode, modality: mode, name: mode, description: '', vendor: '', display_order: 1,
      versions: [{
        id: 'version', version: '1', label: 'Test', available: false, capabilities: {},
        param_schema: [{ key, type: 'select', label: key, options, default: options[0] }],
        base_price_micros: 40000,
        price_rules: [{ param_key: key, param_value: options[1], price_micros: 20000 }],
      }],
    }])
    vi.spyOn(webApi, 'projects').mockResolvedValue({ items: [], total: 0, page: 1, page_size: 10 })
    const task = { id: 'test-task', modality: mode, model_version_id: 'version', status: 'running',
      prompt: 'Sunset', params: { [key]: options[1] }, created_at: new Date().toISOString() } as Task
    const submit = vi.spyOn(webApi, 'createTask').mockResolvedValue(task)
    const editor = mount(Studio, { props: { modality: mode }, global })
    await flushPromises()
    await editor.get('textarea').setValue(task.prompt)
    await editor.findAll('.choices button')[1].trigger('click')
    expect(editor.get('.pb-total-value').text()).toBe('$0.06')
    expect(editor.get('.submit-btn').attributes('disabled')).toBeDefined()
    catalog.models[0].versions[0].available = true
    await flushPromises()
    await editor.get('.submit-btn').trigger('click')
    await flushPromises()
    expect(submit).toHaveBeenCalledWith(expect.objectContaining({ prompt: task.prompt, params: task.params }))
    expect(router.currentRoute.value.path).toBe('/app/tasks/test-task')
    editor.unmount()
    expect(auth.studioDrafts[mode]).toBeUndefined()

    const output = { asset_id: 'output', filename: 'result', kind: mode, content_type: mode, url: '/result' }
    const getTask = vi.spyOn(webApi, 'task').mockResolvedValueOnce(task)
      .mockResolvedValue({ ...task, status: 'succeeded', outputs: [output] })
    vi.spyOn(document, 'hidden', 'get').mockReturnValue(false)
    vi.useFakeTimers({ toFake: ['setInterval', 'clearInterval'] })
    const detail = mount(TaskDetail, { global })
    await flushPromises()
    await vi.advanceTimersByTimeAsync(2000)
    await flushPromises()
    expect(detail.get(mode === 'video' ? '.video-player' : '.img-wrap img').attributes('src')).toBe('/result')
    await vi.advanceTimersByTimeAsync(2000)
    expect(getTask).toHaveBeenCalledTimes(2)
    await detail.findAll('button').find(button => button.text().includes('Reuse settings'))!.trigger('click')
    await flushPromises()
    expect(router.currentRoute.value.path).toBe('/app/create/' + mode)
    expect(auth.studioDrafts[mode]).toMatchObject({ prompt: task.prompt, params: task.params })
    detail.unmount()
  })
})
