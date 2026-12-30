import { beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import { defineComponent } from 'vue'
import CreateAccountModal from '../CreateAccountModal.vue'
import { aliyunEndpoint, aliyunSharedHost } from '@/utils/aliyun'
import text from '@/data/aliyunTextModels.json'
import nativeText from '@/data/aliyunDashScopeTextModels.json'
import { getModelsByPlatform, getPresetMappingsByPlatform } from '@/composables/useModelWhitelist'
import type { AdminGroup } from '@/types'

const { create, showError } = vi.hoisted(() => ({ create: vi.fn(), showError: vi.fn() }))
vi.mock('@/stores/app', () => ({ useAppStore: () => ({ showError, showSuccess: vi.fn(), showInfo: vi.fn() }) }))
vi.mock('@/stores/auth', () => ({ useAuthStore: () => ({ isSimpleMode: false }) }))
vi.mock('@/api/admin', () => ({
  adminAPI: {
    tlsFingerprintProfiles: { list: vi.fn().mockResolvedValue([]) },
    settings: { getSettings: vi.fn().mockResolvedValue({}), getWebSearchEmulationConfig: vi.fn().mockResolvedValue({ enabled: false }) },
    accounts: { create }
  }
}))
vi.mock('@/api/admin/accounts', () => ({ getAntigravityDefaultModelMapping: vi.fn() }))
vi.mock('vue-i18n', async () => ({
  ...await vi.importActual<typeof import('vue-i18n')>('vue-i18n'),
  useI18n: () => ({ t: (key: string) => key })
}))

const ModelList = defineComponent({
  props: { modelValue: Array, baseUrl: String, platform: String, accountType: String },
  emits: ['update:modelValue'],
  template: `<button type="button" data-testid="custom" @click="$emit('update:modelValue', ['qwen-flash'])"></button>`
})
const GroupList = defineComponent({
  props: { platform: String, modelValue: Array }, emits: ['update:modelValue'],
  template: `<button type="button" data-testid="groups" @click="$emit('update:modelValue', [1, 2])"></button>`
})
const workspace = 'https://ws-123.cn-beijing.maas.aliyuncs.com'
async function openModal() {
  const wrapper = mount(CreateAccountModal, {
    props: {
      show: false, proxies: [], groups: [
        { id: 1, platform: 'openai' }, { id: 2, platform: 'all' }, { id: 3, platform: 'dashscope' }
      ] as AdminGroup[]
    },
    global: { stubs: {
      BaseDialog: { props: ['show'], template: '<div v-if="show"><slot/><slot name="footer"/></div>' },
      Icon: true, ProxySelector: true, GroupSelector: GroupList, Select: true, ModelWhitelistSelector: ModelList
    } }
  })
  await wrapper.setProps({ show: true })
  await wrapper.get('[data-testid="provider-aliyun"]').trigger('click')
  await wrapper.get('[data-tour="account-form-name"]').setValue('Beijing')
  await wrapper.get('input[type=password]').setValue('test-key')
  return wrapper
}

describe('Aliyun account setup', () => {
  beforeEach(() => { vi.clearAllMocks() })

  it('offers direct compatible models and posts an ordinary OpenAI API key account', async () => {
    const wrapper = await openModal()
    const modelList = wrapper.getComponent(ModelList)
    expect(modelList.props('modelValue')).toEqual(text)
    expect(modelList.props('accountType')).toBe('apikey')
    expect(wrapper.getComponent(GroupList).props('platform')).toBe('openai')
    expect(wrapper.get('input[name=aliyun-protocol]:checked').attributes('value')).toBe('openai')
    await wrapper.get('[data-testid="account-base-url"]').setValue(workspace + '/api/v1')
    expect(modelList.props('modelValue')).toContain('qwen-image-3.0')
    expect(modelList.props('modelValue')).not.toContain('wan2.7-image')
    expect(modelList.props('modelValue')).not.toContain('qwen3-asr-flash')
    await wrapper.get('form').trigger('submit')
    await flushPromises()
    expect(create).toHaveBeenCalledOnce()
    expect(create.mock.calls[0][0]).toMatchObject({
      platform: 'openai', type: 'apikey', credentials: {
        api_key: 'test-key', base_url: workspace + '/compatible-mode/v1',
        model_mapping: { 'glm-5.4': 'glm-5.4', 'qwen-image-3.0': 'qwen-image-3.0' }
      }
    })
    wrapper.unmount()
  })

  it('switches protocols without carrying over incompatible models, groups or URL paths', async () => {
    const wrapper = await openModal()
    const address = wrapper.get('[data-testid="account-base-url"]')
    await address.setValue(workspace + '/compatible-mode/v1')
    await wrapper.get('[data-testid="groups"]').trigger('click')
    await wrapper.get('[data-testid="custom"]').trigger('click')
    await wrapper.get('input[value=dashscope]').setValue()
    expect((address.element as HTMLInputElement).value).toBe(workspace)
    const selector = wrapper.getComponent(ModelList)
    expect(selector.props('modelValue')).toEqual(expect.arrayContaining([
      ...nativeText, 'wan2.7-image', 'qwen3-asr-flash', 'happywan', 'happyhorse-1.1-i2v'
    ]))
    expect(selector.props('modelValue')).not.toContain('glm-5.4')
    expect(wrapper.getComponent(GroupList).props('platform')).toBe('dashscope')
    expect(wrapper.getComponent(GroupList).props('modelValue')).toEqual([2])
    await address.setValue(aliyunSharedHost + '/api/v1')
    expect(selector.props('modelValue')).not.toContain('happywan')
    expect(selector.props('modelValue')).not.toContain('qwen-image-3.0')
    await wrapper.get('form').trigger('submit')
    await flushPromises()
    expect(create.mock.calls[0][0]).toMatchObject({
      platform: 'dashscope', type: 'apikey', group_ids: [2],
      credentials: { api_key: 'test-key', base_url: aliyunSharedHost, model_mapping: { 'wan2.7-image': 'wan2.7-image' } }
    })
    expect(create.mock.calls[0][0].credentials.model_mapping).not.toHaveProperty('glm-5.4')
    wrapper.unmount()
  })

  it('rejects lookalike URLs and clears the key on leaving Aliyun even for the same storage platform', async () => {
    const wrapper = await openModal()
    await wrapper.get('[data-testid="account-base-url"]').setValue(aliyunSharedHost + '.example.org')
    await wrapper.get('form').trigger('submit')
    expect(showError).toHaveBeenCalledWith('admin.accounts.aliyun.invalidUrl')
    expect(create).not.toHaveBeenCalled()
    await wrapper.findAll('[data-tour=account-form-platform] button').find(b => b.text() === 'OpenAI')!.trigger('click')
    expect(wrapper.find('[data-testid=aliyun-protocol]').exists()).toBe(false)
    await wrapper.get('[data-testid="provider-aliyun"]').trigger('click')
    expect((wrapper.get('input[type=password]').element as HTMLInputElement).value).toBe('')
    expect(wrapper.getComponent(ModelList).props('modelValue')).toEqual(text)
    wrapper.unmount()
  })

  it('uses the same endpoint matrix for mapping presets and the whitelist', () => {
    for (const url of [aliyunSharedHost, workspace, workspace + '/api/v1/', 'https://dashscope-intl.aliyuncs.com']) {
      const native = getModelsByPlatform('dashscope', 'apikey', url)
      const presets = getPresetMappingsByPlatform('dashscope', 'apikey', url)
      expect(presets.map(p => p.to)).toEqual(native)
      expect(native.includes('qwen4-max')).toBe(!url.includes('-intl'))
      expect(native).not.toContain('kimi-k3.1-pro')
    }
    expect(aliyunEndpoint('openai', 'https://coding.dashscope.aliyuncs.com')).toBe('https://coding.dashscope.aliyuncs.com/v1')
    expect(aliyunEndpoint('dashscope', 'https://coding.dashscope.aliyuncs.com/v1')).toBeUndefined()
    expect(aliyunEndpoint('dashscope', 'https://ws.cn-beijing.maas.aliyuncs.com?x=1')).toBeUndefined()
    expect(aliyunEndpoint('openai', 'https://user@dashscope.aliyuncs.com')).toBeUndefined()
  })
})
