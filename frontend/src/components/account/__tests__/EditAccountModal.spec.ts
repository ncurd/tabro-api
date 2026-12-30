import { describe, expect, it, vi } from 'vitest'
import { defineComponent } from 'vue'
import { mount } from '@vue/test-utils'

const { updateAccountMock, checkMixedChannelRiskMock } = vi.hoisted(() => ({
  updateAccountMock: vi.fn(),
  checkMixedChannelRiskMock: vi.fn()
}))

vi.mock('@/stores/app', () => ({
  useAppStore: () => ({
    showError: vi.fn(),
    showSuccess: vi.fn(),
    showInfo: vi.fn()
  })
}))

vi.mock('@/stores/auth', () => ({
  useAuthStore: () => ({
    isSimpleMode: true
  })
}))

vi.mock('@/api/admin', () => ({
  adminAPI: {
    settings: {
      getWebSearchEmulationConfig: vi.fn().mockResolvedValue({ enabled: false }),
      getSettings: vi.fn().mockResolvedValue({})
    },
    accounts: {
      update: updateAccountMock,
      checkMixedChannelRisk: checkMixedChannelRiskMock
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

import EditAccountModal from '../EditAccountModal.vue'

const BaseDialogStub = defineComponent({
  name: 'BaseDialog',
  props: {
    show: {
      type: Boolean,
      default: false
    }
  },
  template: '<div v-if="show"><slot /><slot name="footer" /></div>'
})

const ModelWhitelistSelectorStub = defineComponent({
  name: 'ModelWhitelistSelector',
  props: {
    accountType: String,
    baseUrl: String,
    modelValue: {
      type: Array,
      default: () => []
    }
  },
  emits: ['update:modelValue'],
  template: `
    <div>
      <button
        type="button"
        data-testid="rewrite-to-snapshot"
        @click="$emit('update:modelValue', ['gpt-5.2-2025-12-11'])"
      >
        rewrite
      </button>
      <span data-testid="model-whitelist-value">
        {{ Array.isArray(modelValue) ? modelValue.join(',') : '' }}
      </span>
    </div>
  `
})

function buildAccount() {
  return {
    id: 1,
    name: 'OpenAI Key',
    notes: '',
    platform: 'openai',
    type: 'apikey',
    credentials: {
      api_key: 'sk-test',
      base_url: 'https://api.openai.com',
      model_mapping: {
        'gpt-5.2': 'gpt-5.2'
      }
    },
    extra: {},
    proxy_id: null,
    concurrency: 1,
    priority: 1,
    rate_multiplier: 1,
    status: 'active',
    group_ids: [],
    expires_at: null,
    auto_pause_on_expired: false
  } as any
}

function mountModal(account = buildAccount()) {
  return mount(EditAccountModal, {
    props: {
      show: false,
      account,
      proxies: [],
      groups: []
    },
    global: {
      stubs: {
        BaseDialog: BaseDialogStub,
        Select: true,
        Icon: true,
        ProxySelector: true,
        GroupSelector: true,
        ModelWhitelistSelector: ModelWhitelistSelectorStub
      }
    }
  })
}

describe('EditAccountModal', () => {
  it('passes the editable Aliyun base URL to model suggestions while retaining the saved whitelist', async () => {
    const account = buildAccount()
    account.credentials.base_url = 'https://coding.dashscope.aliyuncs.com/v1'
    account.credentials.model_mapping = { 'my-qwen-alias': 'my-qwen-alias' }
    const wrapper = mountModal(account)
    await wrapper.setProps({ show: true })
    expect(wrapper.findComponent(ModelWhitelistSelectorStub).props('baseUrl')).toBe(account.credentials.base_url)
    expect(wrapper.get('[data-testid="model-whitelist-value"]').text()).toBe('my-qwen-alias')
    wrapper.unmount()
  })

  it.each([
    ['openai', 'compatible', 'https://cn-beijing.maas.qianwenaiapi.com/compatible-mode/v1'],
    ['dashscope', 'native', 'https://cn-beijing.maas.qianwenaiapi.com']
  ])('resets a cleared %s URL to Beijing and keeps the key and model selection', async (platform, label, expected) => {
    const account = buildAccount()
    account.platform = platform
    const workspace = 'https://ws.cn-beijing.maas.aliyuncs.com'
    account.credentials.base_url = platform === 'openai' ? workspace + '/compatible-mode/v1' : workspace
    account.credentials.model_mapping = { 'my-chat': 'qwen-plus' }
    updateAccountMock.mockReset()
    updateAccountMock.mockResolvedValue(account)
    const wrapper = mountModal(account)
    await wrapper.setProps({ show: true })
    expect(wrapper.get('[data-testid=aliyun-saved-mode]').text()).toContain('admin.accounts.aliyun.' + label)
    await wrapper.get('[data-testid=account-base-url]').setValue('')
    await wrapper.get('form').trigger('submit.prevent')
    expect(updateAccountMock.mock.calls[0][1].credentials).toMatchObject({
      api_key: 'sk-test', base_url: expected, model_mapping: { 'my-chat': 'qwen-plus' }
    })
    wrapper.unmount()
  })

  it('edits the regional Qianwen endpoint as an Aliyun account without changing its model mappings', async () => {
    const account = buildAccount()
    const host = 'https://cn-beijing.maas.qianwenaiapi.com'
    account.credentials.base_url = host + '/compatible-mode/v1'
    account.credentials.model_mapping = { 'my-chat': 'qwen-plus' }
    updateAccountMock.mockReset().mockResolvedValue(account)
    const wrapper = mountModal(account)
    await wrapper.setProps({ show: true })
    expect(wrapper.get('[data-testid=aliyun-saved-mode]').text()).toContain('admin.accounts.aliyun.compatible')
    await wrapper.get('[data-testid=account-base-url]').setValue(host)
    await wrapper.get('form').trigger('submit.prevent')
    expect(updateAccountMock.mock.calls[0][1].credentials).toMatchObject({
      api_key: 'sk-test', base_url: account.credentials.base_url, model_mapping: { 'my-chat': 'qwen-plus' }
    })
    wrapper.unmount()
  })

  it('reopening the same account rehydrates the OpenAI whitelist from props', async () => {
    const account = buildAccount()
    updateAccountMock.mockReset()
    checkMixedChannelRiskMock.mockReset()
    checkMixedChannelRiskMock.mockResolvedValue({ has_risk: false })
    updateAccountMock.mockResolvedValue(account)

    const wrapper = mountModal(account)
    await wrapper.setProps({ show: true })

    expect(wrapper.get('[data-testid="model-whitelist-value"]').text()).toBe('gpt-5.2')

    await wrapper.get('[data-testid="rewrite-to-snapshot"]').trigger('click')
    expect(wrapper.get('[data-testid="model-whitelist-value"]').text()).toBe('gpt-5.2-2025-12-11')

    await wrapper.setProps({ show: false })
    await wrapper.setProps({ show: true })

    expect(wrapper.get('[data-testid="model-whitelist-value"]').text()).toBe('gpt-5.2')

    await wrapper.get('form#edit-account-form').trigger('submit.prevent')

    expect(updateAccountMock).toHaveBeenCalledTimes(1)
    expect(updateAccountMock.mock.calls[0]?.[1]?.credentials?.model_mapping).toEqual({
      'gpt-5.2': 'gpt-5.2'
    })
  })

  it('passes OAuth availability context without removing an existing retired-model whitelist', async () => {
    const account = buildAccount()
    account.type = 'oauth'
    account.credentials = {
      access_token: 'test-token',
      model_mapping: { 'gpt-5.4': 'gpt-5.4' }
    }
    updateAccountMock.mockReset()
    checkMixedChannelRiskMock.mockResolvedValue({ has_risk: false })
    updateAccountMock.mockResolvedValue(account)
    const wrapper = mountModal(account)
    await wrapper.setProps({ show: true })

    expect(wrapper.findComponent(ModelWhitelistSelectorStub).props('accountType')).toBe('oauth')
    expect(wrapper.get('[data-testid="model-whitelist-value"]').text()).toBe('gpt-5.4')
    await wrapper.get('form#edit-account-form').trigger('submit.prevent')
    expect(updateAccountMock.mock.calls[0]?.[1]?.credentials?.model_mapping).toEqual({
      'gpt-5.4': 'gpt-5.4'
    })
  })

  it.each([
    ['dashscope', 'https://dashscope.aliyuncs.com'],
    ['volcengine_ark', 'https://ark.cn-beijing.volces.com/api/v3']
  ])('preserves media credentials and uses the %s default endpoint', async (platform, baseURL) => {
    const account = buildAccount()
    account.platform = platform
    account.credentials = { api_key: 'media-key', model_mapping: { 'video-alias': 'ep-private' } }
    updateAccountMock.mockReset()
    updateAccountMock.mockResolvedValue(account)
    const wrapper = mountModal(account)
    await wrapper.setProps({ show: true })
    await wrapper.get('form#edit-account-form').trigger('submit.prevent')
    expect(updateAccountMock.mock.calls[0]?.[1]?.credentials).toMatchObject({
      api_key: 'media-key', base_url: baseURL, model_mapping: { 'video-alias': 'ep-private' }
    })
  })

  it('keeps the HappyWan workspace endpoint and model mapping when saving a DashScope account', async () => {
    const account = buildAccount()
    account.platform = 'dashscope'
    account.credentials = {
      api_key: 'media-key',
      base_url: 'https://workspace-123.cn-beijing.maas.aliyuncs.com',
      model_mapping: { 'my-video': 'happywan-prime' }
    }
    updateAccountMock.mockReset()
    updateAccountMock.mockResolvedValue(account)
    const wrapper = mountModal(account)
    await wrapper.setProps({ show: true })
    expect(wrapper.text()).toContain('admin.accounts.media.wanBaseUrlHint')
    await wrapper.get('form#edit-account-form').trigger('submit.prevent')
    expect(updateAccountMock.mock.calls[0]?.[1]?.credentials).toMatchObject(account.credentials)
    wrapper.unmount()
  })

  it('keeps Azure subscription credentials while updating its region', async () => {
    const account = buildAccount()
    account.platform = 'azure_speech'
    account.credentials = { subscription_key: 'speech-key', region: 'eastus', tts_endpoint: 'https://speech.example/tts' }
    updateAccountMock.mockReset()
    updateAccountMock.mockResolvedValue(account)
    const wrapper = mountModal(account)
    await wrapper.setProps({ show: true })
    await wrapper.get('input[placeholder="eastus"]').setValue('southeastasia')
    await wrapper.get('form#edit-account-form').trigger('submit.prevent')
    const credentials = updateAccountMock.mock.calls[0]?.[1]?.credentials
    expect(credentials).toMatchObject({ subscription_key: 'speech-key', region: 'southeastasia', tts_endpoint: 'https://speech.example/tts' })
    expect(credentials).not.toHaveProperty('api_key')
    expect(credentials).not.toHaveProperty('base_url')
  })

})
