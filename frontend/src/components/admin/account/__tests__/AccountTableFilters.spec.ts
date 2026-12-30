import { mount } from '@vue/test-utils'
import { describe, expect, it, vi } from 'vitest'
import AccountTableFilters from '../AccountTableFilters.vue'
import PlatformTypeBadge from '@/components/common/PlatformTypeBadge.vue'
vi.mock('vue-i18n', async () => {
  const labels: Record<string, string> = {
    'admin.accounts.aliyun.name': '阿里云',
    'admin.accounts.aliyun.compatible': 'OpenAI 兼容',
    'admin.accounts.aliyun.native': 'DashScope 原生'
  }
  return { ...await vi.importActual<typeof import('vue-i18n')>('vue-i18n'), useI18n: () => ({ t: (key: string) => labels[key] || key }) }
})

describe('Account platform labels and filters', () => {
  it('keeps OpenAI and both Alibaba Cloud options distinct without resetting other filters', async () => {
    const filters = { platform: '', status: 'active', type: 'apikey' }
    const changed = vi.fn()
    const wrapper = mount(AccountTableFilters, {
      props: { searchQuery: '', filters, 'onUpdate:filters': changed },
      global: {
        stubs: {
          SearchInput: true,
          Select: {
            props: ['modelValue', 'options'],
            emits: ['update:modelValue'],
            template: `<select :value="modelValue" @change="$emit('update:modelValue', $event.target.value)">
              <option v-for="opt in options" :key="opt.value" :value="opt.value">{{ opt.label }}</option>
            </select>`
          }
        }
      }
    })
    const selector = wrapper.get('select')
    for (const [value, label] of [['openai', 'OpenAI'], ['aliyun_openai', '阿里云 · OpenAI 兼容'], ['dashscope', '阿里云 · DashScope 原生']]) {
      expect(selector.get(`option[value="${value}"]`).text()).toBe(label)
      await selector.setValue(value)
      expect(changed).toHaveBeenLastCalledWith({ ...filters, platform: value })
    }
    wrapper.unmount()
  })

  it.each([
    ['openai', 'openai', '阿里云 · OpenAI 兼容'],
    ['dashscope', undefined, '阿里云 · DashScope 原生'],
    ['openai', undefined, 'OpenAI'],
    ['gemini', undefined, 'Gemini'],
    ['azure_speech', undefined, 'Azure Speech'],
    ['volcengine_ark', undefined, 'Volcengine Ark']
  ] as const)('labels %s accounts with mode %s', (platform, aliyunMode, label) => {
    const wrapper = mount(PlatformTypeBadge, {
      props: { platform, type: 'apikey', aliyunMode },
      global: { stubs: { Icon: true, PlatformIcon: true } }
    })
    expect(wrapper.text()).toBe(label + 'Key')
    wrapper.unmount()
  })
})
