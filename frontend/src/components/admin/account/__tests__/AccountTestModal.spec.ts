import { flushPromises, mount } from '@vue/test-utils'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import AccountTestModal from '../AccountTestModal.vue'

const { getAvailableModels, copyToClipboard } = vi.hoisted(() => ({
  getAvailableModels: vi.fn(),
  copyToClipboard: vi.fn()
}))

vi.mock('@/api/admin', () => ({
  adminAPI: {
    accounts: {
      getAvailableModels
    }
  }
}))

vi.mock('@/composables/useClipboard', () => ({
  useClipboard: () => ({
    copyToClipboard
  })
}))

vi.mock('vue-i18n', async () => {
  const actual = await vi.importActual<typeof import('vue-i18n')>('vue-i18n')
  const messages: Record<string, string> = {
    'admin.accounts.geminiImagePromptDefault': 'Generate a cute orange cat astronaut sticker on a clean pastel background.'
  }
  return {
    ...actual,
    useI18n: () => ({
      t: (key: string, params?: Record<string, string | number>) => {
        if (key === 'admin.accounts.geminiImageReceived' && params?.count) {
          return `received-${params.count}`
        }
        return messages[key] || key
      }
    })
  }
})

function createStreamResponse(lines: string[]) {
  const encoder = new TextEncoder()
  const chunks = lines.map((line) => encoder.encode(line))
  let index = 0

  return {
    ok: true,
    body: {
      getReader: () => ({
        read: vi.fn().mockImplementation(async () => {
          if (index < chunks.length) {
            return { done: false, value: chunks[index++] }
          }
          return { done: true, value: undefined }
        })
      })
    }
  } as Response
}

function mountModal(overrides: Record<string, unknown> = {}) {
  return mount(AccountTestModal, {
    props: {
      show: false,
      account: {
        id: 42,
        name: 'Gemini Image Test',
        platform: 'gemini',
        type: 'apikey',
        status: 'active',
        ...overrides
      }
    } as any,
    global: {
      stubs: {
        BaseDialog: { template: '<div><slot /><slot name="footer" /></div>' },
        Select: {
          props: ['modelValue', 'options'],
          template: '<div class="select-stub"><div v-for="option in options" :key="option.id">{{ option.id }}</div></div>'
        },
        TextArea: {
          props: ['modelValue'],
          emits: ['update:modelValue'],
          template: '<textarea class="textarea-stub" :value="modelValue" @input="$emit(\'update:modelValue\', $event.target.value)" />'
        },
        Icon: true
      }
    }
  })
}

describe('AccountTestModal', () => {
  beforeEach(() => {
    getAvailableModels.mockResolvedValue([
      { id: 'gemini-2.0-flash', display_name: 'Gemini 2.0 Flash' },
      { id: 'gemini-2.5-flash-image', display_name: 'Gemini 2.5 Flash Image' },
      { id: 'gemini-3.1-flash-image', display_name: 'Gemini 3.1 Flash Image' }
    ])
    copyToClipboard.mockReset()
    Object.defineProperty(globalThis, 'localStorage', {
      value: {
        getItem: vi.fn((key: string) => (key === 'auth_token' ? 'test-token' : null)),
        setItem: vi.fn(),
        removeItem: vi.fn(),
        clear: vi.fn()
      },
      configurable: true
    })
    global.fetch = vi.fn().mockResolvedValue(
      createStreamResponse([
        'data: {"type":"test_start","model":"gemini-2.5-flash-image"}\n',
        'data: {"type":"image","image_url":"data:image/png;base64,QUJD","mime_type":"image/png"}\n',
        'data: {"type":"test_complete","success":true}\n'
      ])
    ) as any
  })

  afterEach(() => {
    vi.restoreAllMocks()
  })

  it.each(['openai', 'dashscope'])('tests a permitted text alias before expensive or media models on %s', async (platform) => {
    const base = 'https://myspace.cn-beijing.maas.aliyuncs.com'
    const wrapper = mountModal({
      platform,
      credentials: {
        base_url: platform === 'dashscope' ? base : base + '/compatible-mode/v1',
        model_mapping: { draw: 'qwen-image-3.0', chat: 'qwen-flash', expensive: 'qwen4-max' }
      }
    })
    getAvailableModels.mockResolvedValueOnce([{ id: 'draw' }, { id: 'expensive' }, { id: 'chat' }])
    await wrapper.setProps({ show: true })
    await flushPromises()
    expect(wrapper.get('.select-stub').text()).toBe('chatexpensive')
    const start = wrapper.findAll('button').find(button => button.text().includes('admin.accounts.startTest'))!
    await start.trigger('click')
    await flushPromises()
    const [, request] = vi.mocked(global.fetch).mock.calls[0]
    expect(JSON.parse(String(request?.body))).toEqual({ model_id: 'chat', prompt: '' })
    wrapper.unmount()
  })

  it.each(['openai', 'dashscope'])('keeps media-only %s accounts out of the chat test', async (platform) => {
    const wrapper = mountModal({
      platform,
      credentials: { base_url: platform === 'openai' ? 'https://dashscope.aliyuncs.com/compatible-mode/v1' : 'https://dashscope.aliyuncs.com' }
    })
    getAvailableModels.mockResolvedValueOnce([{ id: 'qwen-image-2.1-pro' }, { id: 'wan2.7-i2v' }, { id: 'fun-asr-realtime' }])
    await wrapper.setProps({ show: true })
    await flushPromises()
    expect(wrapper.text()).toContain('admin.accounts.aliyun.noTextTest')
    expect(wrapper.find('.select-stub').exists()).toBe(false)
    const start = wrapper.findAll('button').find(button => button.text().includes('admin.accounts.startTest'))!
    expect(start.attributes('disabled')).toBeDefined()
    await start.trigger('click')
    expect(global.fetch).not.toHaveBeenCalled()
    wrapper.unmount()
  })

  it('omits compatible-only text models on DashScope', async () => {
    const wrapper = mountModal({ platform: 'dashscope' })
    getAvailableModels.mockResolvedValueOnce([{ id: 'glm-5.4' }, { id: 'qwen-plus' }])
    await wrapper.setProps({ show: true })
    await flushPromises()
    expect(wrapper.get('.select-stub').text()).toBe('qwen-plus')
    wrapper.unmount()
  })

  it('gemini 图片模型测试会携带提示词并渲染图片预览', async () => {
    const wrapper = mountModal()
    await wrapper.setProps({ show: true })
    await flushPromises()

    const promptInput = wrapper.find('textarea.textarea-stub')
    expect(promptInput.exists()).toBe(true)
    await promptInput.setValue('draw a tiny orange cat astronaut')

    const buttons = wrapper.findAll('button')
    const startButton = buttons.find((button) => button.text().includes('admin.accounts.startTest'))
    expect(startButton).toBeTruthy()

    await startButton!.trigger('click')
    await flushPromises()
    await flushPromises()

    expect(global.fetch).toHaveBeenCalledTimes(1)
    const [, request] = (global.fetch as any).mock.calls[0]
    expect(JSON.parse(request.body)).toEqual({
      model_id: 'gemini-3.1-flash-image',
      prompt: 'draw a tiny orange cat astronaut'
    })

    const preview = wrapper.find('img[alt="gemini-test-image-1"]')
    expect(preview.exists()).toBe(true)
    expect(preview.attributes('src')).toBe('data:image/png;base64,QUJD')
  })
})
