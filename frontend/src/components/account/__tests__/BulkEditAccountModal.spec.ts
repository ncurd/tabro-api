import { describe, expect, it, vi, beforeEach } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import BulkEditAccountModal from '../BulkEditAccountModal.vue'
import ModelWhitelistSelector from '../ModelWhitelistSelector.vue'
import { adminAPI } from '@/api/admin'
import aliyunTextModels from '@/data/aliyunTextModels.json'

vi.mock('@/stores/app', () => ({
  useAppStore: () => ({
    showError: vi.fn(),
    showSuccess: vi.fn(),
    showInfo: vi.fn()
  })
}))

vi.mock('@/api/admin', () => ({
  adminAPI: {
    settings: {
      getWebSearchEmulationConfig: vi.fn().mockResolvedValue({ enabled: false }),
      getSettings: vi.fn().mockResolvedValue({})
    },
    accounts: {
      bulkUpdate: vi.fn(),
      checkMixedChannelRisk: vi.fn()
    }
  }
}))

vi.mock('@/api/admin/accounts', () => ({
  getAntigravityDefaultModelMapping: vi.fn()
}))

vi.mock('vue-i18n', async () => {
  const actual = await vi.importActual<typeof import('vue-i18n')>('vue-i18n')
  return {
    ...actual,
    useI18n: () => ({
      t: (key: string) => key
    })
  }
})

function mountModal(extraProps: Record<string, unknown> = {}) {
  return mount(BulkEditAccountModal, {
    props: {
      show: true,
      accountIds: [1, 2],
      selectedPlatforms: ['antigravity'],
      selectedTypes: ['apikey'],
      proxies: [],
      groups: [],
      ...extraProps
    } as any,
    global: {
      stubs: {
        BaseDialog: { template: '<div><slot /><slot name="footer" /></div>' },
        ConfirmDialog: true,
        Select: {
          props: ['modelValue', 'options'],
          emits: ['update:modelValue'],
          template: `
            <select
              v-bind="$attrs"
              :value="modelValue"
              @change="$emit('update:modelValue', $event.target.value)"
            >
              <option v-for="option in options" :key="option.value" :value="option.value">
                {{ option.label }}
              </option>
            </select>
          `
        },
        ProxySelector: true,
        GroupSelector: true,
        Icon: true
      }
    }
  })
}

describe('BulkEditAccountModal', () => {
  beforeEach(() => {
    vi.mocked(adminAPI.accounts.bulkUpdate).mockReset()
    vi.mocked(adminAPI.accounts.checkMixedChannelRisk).mockReset()

    vi.mocked(adminAPI.accounts.bulkUpdate).mockResolvedValue({
      success: 2,
      failed: 0,
      results: []
    } as any)
    vi.mocked(adminAPI.accounts.checkMixedChannelRisk).mockResolvedValue({
      has_risk: false
    } as any)
  })

  it('filters OAuth-retired OpenAI suggestions when a bulk selection includes OAuth accounts', async () => {
    const wrapper = mountModal({
      selectedPlatforms: ['openai'],
      selectedTypes: ['oauth', 'apikey']
    })
    const selector = wrapper.findComponent(ModelWhitelistSelector)
    await selector.find('div.cursor-pointer').trigger('click')
    const modelOptions = selector.findAll('button').map(button => button.text())
    expect(modelOptions).toContain('gpt-5.6-terra')
    expect(modelOptions).toContain('gpt-6.1-sol')
    expect(modelOptions).toContain('gpt-6-sol')
    expect(modelOptions).toContain('gpt-6-luna')
    expect(modelOptions).not.toContain('gpt-5.4')
    expect(modelOptions).not.toContain('gpt-5.4-mini')

    const mappingTab = wrapper.findAll('button').find(button => button.text().includes('admin.accounts.modelMapping'))
    await mappingTab!.trigger('click')
    const presetLabels = wrapper.findAll('button').map(button => button.text())
    expect(presetLabels).not.toContain('+ GPT-5.4')
    expect(presetLabels).not.toContain('+ GPT-5.2')
    expect(presetLabels).toContain('+ Haiku→5.6 Luna')
    expect(presetLabels).toContain('+ GPT-6.1 Sol')
    expect(presetLabels).toContain('+ GPT-6 Sol')
    expect(presetLabels).toContain('+ GPT-6 Luna')
  })

  it('uses the bulk base URL for Aliyun suggestions only when that field is enabled', async () => {
    const wrapper = mountModal({ selectedPlatforms: ['openai'], selectedTypes: ['apikey'] })
    const selector = wrapper.findComponent(ModelWhitelistSelector)
    expect(selector.props('baseUrl')).toBeUndefined()
    await wrapper.get('#bulk-edit-base-url-enabled').setValue(true)
    await wrapper.get('#bulk-edit-base-url').setValue('https://coding.dashscope.aliyuncs.com/v1')
    expect(selector.props('baseUrl')).toBe('https://coding.dashscope.aliyuncs.com/v1')
    await selector.get('div.cursor-pointer').trigger('click')
    expect(selector.findAll('button').map(button => button.text())).toContain(aliyunTextModels[0])
    expect(selector.findAll('button').map(button => button.text())).not.toContain('gpt-6.2-astra')
    await wrapper.get('#bulk-edit-base-url-enabled').setValue(false)
    expect(selector.props('baseUrl')).toBeUndefined()
    expect(selector.findAll('button').map(button => button.text())).toContain('gpt-6.2-astra')
    wrapper.unmount()
  })

  it.each([
    ['openai', 'https://ws.cn-beijing.maas.aliyuncs.com/compatible-mode/v1', 'glm-5.4'],
    ['dashscope', 'https://ws.cn-beijing.maas.aliyuncs.com', 'happywan']
  ])('uses a shared %s endpoint for suggestions without sending an endpoint change', async (platform, selectedBaseUrl, model) => {
    const wrapper = mountModal({ selectedPlatforms: [platform], selectedTypes: ['apikey'], selectedBaseUrl })
    const selector = wrapper.getComponent(ModelWhitelistSelector)
    expect(selector.props('baseUrl')).toBe(selectedBaseUrl)
    await wrapper.get('#bulk-edit-model-restriction-enabled').setValue(true)
    await selector.get('div.cursor-pointer').trigger('click')
    const buttons = selector.findAll('button')
    const option = buttons.find(button => button.find('span.truncate').exists() && button.get('span.truncate').text() === model)
    expect(option).toBeDefined()
    expect(buttons.map(button => button.text())).not.toContain('gpt-6.2-astra')
    await option!.trigger('click')
    await wrapper.get('#bulk-edit-account-form').trigger('submit.prevent')
    await flushPromises()
    expect(adminAPI.accounts.bulkUpdate).toHaveBeenCalledWith([1, 2], {
      credentials: { model_mapping: { [model]: model } }
    })
    wrapper.unmount()
  })

  it('keeps the shared Aliyun endpoint for mapping presets when a proposed address change is cancelled', async () => {
    const wrapper = mountModal({ selectedPlatforms: ['openai'], selectedTypes: ['apikey'], selectedBaseUrl: 'https://dashscope.aliyuncs.com/compatible-mode/v1' })
    const mappingTab = wrapper.findAll('button').find(button => button.text().includes('admin.accounts.modelMapping'))
    await mappingTab!.trigger('click')
    expect(wrapper.text()).toContain('qwen-flash')
    await wrapper.get('#bulk-edit-base-url-enabled').setValue(true)
    await wrapper.get('#bulk-edit-base-url').setValue('https://ws.cn-beijing.maas.aliyuncs.com')
    expect(wrapper.text()).toContain('qwen-image-3.0-pro')
    await wrapper.get('#bulk-edit-base-url-enabled').setValue(false)
    expect(wrapper.text()).not.toContain('qwen-image-3.0-pro')
    expect(wrapper.text()).toContain('qwen-flash')
    wrapper.unmount()
  })

  it.each([
    ['openai', 'https://cn-beijing.maas.qianwenaiapi.com', 'https://cn-beijing.maas.qianwenaiapi.com/compatible-mode/v1'],
    ['dashscope', 'https://cn-beijing.maas.qianwenaiapi.com/api/v1', 'https://cn-beijing.maas.qianwenaiapi.com'],
    ['openai', 'https://ws.cn-beijing.maas.aliyuncs.com', 'https://ws.cn-beijing.maas.aliyuncs.com/compatible-mode/v1'],
    ['dashscope', 'https://ws.cn-beijing.maas.aliyuncs.com/api/v1', 'https://ws.cn-beijing.maas.aliyuncs.com']
  ])('normalizes an explicit endpoint change for %s only', async (platform, entered, expected) => {
    const wrapper = mountModal({ selectedPlatforms: [platform], selectedTypes: ['apikey'] })
    await wrapper.get('#bulk-edit-base-url-enabled').setValue(true)
    await wrapper.get('#bulk-edit-base-url').setValue(entered)
    await wrapper.get('#bulk-edit-account-form').trigger('submit.prevent')
    await flushPromises()
    expect(adminAPI.accounts.bulkUpdate).toHaveBeenCalledWith([1, 2], { credentials: { base_url: expected } })
    wrapper.unmount()
  })

  it('does not write a shared service address to accounts using different protocols', async () => {
    const wrapper = mountModal({ selectedPlatforms: ['openai', 'dashscope'], selectedTypes: ['apikey'] })
    await wrapper.get('#bulk-edit-base-url-enabled').setValue(true)
    await wrapper.get('#bulk-edit-base-url').setValue('https://ws.cn-beijing.maas.aliyuncs.com')
    await wrapper.get('#bulk-edit-account-form').trigger('submit.prevent')
    await flushPromises()
    expect(adminAPI.accounts.bulkUpdate).not.toHaveBeenCalled()
    wrapper.unmount()
  })

  it('antigravity 白名单包含 Gemini 图片模型且过滤掉普通 GPT 模型', async () => {
    const wrapper = mountModal()
    const selector = wrapper.findComponent(ModelWhitelistSelector)
    expect(selector.exists()).toBe(true)

    await selector.find('div.cursor-pointer').trigger('click')

    expect(wrapper.text()).toContain('gemini-3.1-flash-image')
    expect(wrapper.text()).toContain('gemini-2.5-flash-image')
    expect(wrapper.text()).not.toContain('gpt-5.3-codex')
  })

  it('antigravity 映射预设包含图片映射并过滤 OpenAI 预设', async () => {
    const wrapper = mountModal()

    const mappingTab = wrapper.findAll('button').find((btn) => btn.text().includes('admin.accounts.modelMapping'))
    expect(mappingTab).toBeTruthy()
    await mappingTab!.trigger('click')

    expect(wrapper.text()).toContain('3.1-Flash-Image透传')
    expect(wrapper.text()).toContain('3-Pro-Image→3.1')
    expect(wrapper.text()).not.toContain('GPT-5.3 Codex Spark')
  })

  it('仅勾选模型限制且白名单留空时，应提交空 model_mapping 以支持所有模型', async () => {
    const wrapper = mountModal({
      selectedPlatforms: ['anthropic'],
      selectedTypes: ['apikey']
    })

    await wrapper.get('#bulk-edit-model-restriction-enabled').setValue(true)
    await wrapper.get('#bulk-edit-account-form').trigger('submit.prevent')
    await flushPromises()

    expect(adminAPI.accounts.bulkUpdate).toHaveBeenCalledTimes(1)
    expect(adminAPI.accounts.bulkUpdate).toHaveBeenCalledWith([1, 2], {
      credentials: {
        model_mapping: {}
      }
    })
  })

  it('OpenAI 账号批量编辑可开启自动透传', async () => {
    const wrapper = mountModal({
      selectedPlatforms: ['openai'],
      selectedTypes: ['oauth']
    })

    await wrapper.get('#bulk-edit-openai-passthrough-enabled').setValue(true)
    await wrapper.get('#bulk-edit-openai-passthrough-toggle').trigger('click')
    await wrapper.get('#bulk-edit-account-form').trigger('submit.prevent')
    await flushPromises()

    expect(adminAPI.accounts.bulkUpdate).toHaveBeenCalledTimes(1)
    expect(adminAPI.accounts.bulkUpdate).toHaveBeenCalledWith([1, 2], {
      extra: {
        openai_passthrough: true
      }
    })
  })

  it('OpenAI OAuth 批量编辑应提交 OAuth 专属 WS mode 字段', async () => {
    const wrapper = mountModal({
      selectedPlatforms: ['openai'],
      selectedTypes: ['oauth']
    })

    await wrapper.get('#bulk-edit-openai-ws-mode-enabled').setValue(true)
    await wrapper.get('[data-testid="bulk-edit-openai-ws-mode-select"]').setValue('passthrough')
    await wrapper.get('#bulk-edit-account-form').trigger('submit.prevent')
    await flushPromises()

    expect(adminAPI.accounts.bulkUpdate).toHaveBeenCalledTimes(1)
    expect(adminAPI.accounts.bulkUpdate).toHaveBeenCalledWith([1, 2], {
      extra: {
        openai_oauth_responses_websockets_v2_mode: 'passthrough',
        openai_oauth_responses_websockets_v2_enabled: true
      }
    })
  })

  it('OpenAI API Key 批量编辑不显示 WS mode 入口', () => {
    const wrapper = mountModal({
      selectedPlatforms: ['openai'],
      selectedTypes: ['apikey']
    })

    expect(wrapper.find('#bulk-edit-openai-ws-mode-enabled').exists()).toBe(false)
  })

  it('OpenAI 账号批量编辑可关闭自动透传', async () => {
    const wrapper = mountModal({
      selectedPlatforms: ['openai'],
      selectedTypes: ['apikey']
    })

    await wrapper.get('#bulk-edit-openai-passthrough-enabled').setValue(true)
    await wrapper.get('#bulk-edit-account-form').trigger('submit.prevent')
    await flushPromises()

    expect(adminAPI.accounts.bulkUpdate).toHaveBeenCalledTimes(1)
    expect(adminAPI.accounts.bulkUpdate).toHaveBeenCalledWith([1, 2], {
      extra: {
        openai_passthrough: false,
        openai_oauth_passthrough: false
      }
    })
  })

  it('开启 OpenAI 自动透传时不再同时提交模型限制', async () => {
    const wrapper = mountModal({
      selectedPlatforms: ['openai'],
      selectedTypes: ['oauth']
    })

    await wrapper.get('#bulk-edit-openai-passthrough-enabled').setValue(true)
    await wrapper.get('#bulk-edit-openai-passthrough-toggle').trigger('click')
    await wrapper.get('#bulk-edit-model-restriction-enabled').setValue(true)
    await wrapper.get('#bulk-edit-account-form').trigger('submit.prevent')
    await flushPromises()

    expect(adminAPI.accounts.bulkUpdate).toHaveBeenCalledTimes(1)
    expect(adminAPI.accounts.bulkUpdate).toHaveBeenCalledWith([1, 2], {
      extra: {
        openai_passthrough: true
      }
    })
    expect(wrapper.text()).toContain('admin.accounts.openai.modelRestrictionDisabledByPassthrough')
  })
})
