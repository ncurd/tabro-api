<template>
  <AppLayout>
    <div class="space-y-6">
      <div class="flex flex-col gap-4 lg:flex-row lg:items-end lg:justify-between">
      <div>
        <h1 class="text-2xl font-bold text-gray-900 dark:text-white">模型价格</h1>
        <p class="mt-1 text-sm text-gray-500 dark:text-gray-400">
          当前账户可用分组的模型价格。
        </p>
      </div>
      <button class="btn btn-secondary inline-flex items-center gap-2 self-start lg:self-auto" :disabled="loading" @click="loadPricing">
        <Icon name="refresh" size="sm" :class="{ 'animate-spin': loading }" />
        <span>刷新</span>
      </button>
    </div>

    <div class="grid gap-4 md:grid-cols-3">
      <div class="rounded-lg border border-gray-200 bg-white p-4 dark:border-dark-700 dark:bg-dark-800">
        <p class="text-sm text-gray-500 dark:text-gray-400">可用分组</p>
        <p class="mt-2 text-2xl font-semibold text-gray-900 dark:text-white">{{ groups.length }}</p>
      </div>
      <div class="rounded-lg border border-gray-200 bg-white p-4 dark:border-dark-700 dark:bg-dark-800">
        <p class="text-sm text-gray-500 dark:text-gray-400">可用模型</p>
        <p class="mt-2 text-2xl font-semibold text-gray-900 dark:text-white">{{ totalModels }}</p>
      </div>
      <div class="rounded-lg border border-gray-200 bg-white p-4 dark:border-dark-700 dark:bg-dark-800">
        <p class="text-sm text-gray-500 dark:text-gray-400">价格单位</p>
        <p class="mt-2 text-xl font-semibold text-gray-900 dark:text-white">积分</p>
      </div>
    </div>

      <div class="flex flex-col gap-3 rounded-lg border border-gray-200 bg-white p-4 dark:border-dark-700 dark:bg-dark-800 lg:flex-row lg:items-center lg:justify-between">
      <div class="flex flex-wrap gap-2">
        <button
          class="rounded-md px-3 py-1.5 text-sm font-medium transition"
          :class="selectedGroupId === 'all' ? activeFilterClass : idleFilterClass"
          @click="selectedGroupId = 'all'"
        >
          全部分组
        </button>
        <button
          v-for="group in groups"
          :key="group.id"
          class="rounded-md px-3 py-1.5 text-sm font-medium transition"
          :class="selectedGroupId === group.id ? activeFilterClass : idleFilterClass"
          @click="selectedGroupId = group.id"
        >
          {{ group.name }}
        </button>
      </div>
      <div class="relative w-full lg:w-80">
        <Icon name="search" size="sm" class="absolute left-3 top-1/2 -translate-y-1/2 text-gray-400" />
        <input
          v-model.trim="searchQuery"
          class="input pl-9"
          type="search"
          placeholder="搜索模型"
        />
      </div>
    </div>

      <div v-if="loading" class="flex min-h-64 items-center justify-center rounded-lg border border-gray-200 bg-white dark:border-dark-700 dark:bg-dark-800">
      <div class="h-10 w-10 animate-spin rounded-full border-4 border-primary-500 border-t-transparent"></div>
    </div>

      <div v-else-if="error" class="rounded-lg border border-red-200 bg-red-50 p-4 text-sm text-red-700 dark:border-red-900/50 dark:bg-red-900/20 dark:text-red-200">
      {{ error }}
    </div>

      <div v-else-if="filteredGroups.length === 0" class="rounded-lg border border-gray-200 bg-white p-10 text-center dark:border-dark-700 dark:bg-dark-800">
      <p class="text-base font-medium text-gray-900 dark:text-white">暂无可用价格</p>
      <p class="mt-1 text-sm text-gray-500 dark:text-gray-400">当前筛选条件下没有可展示的模型。</p>
    </div>

      <div v-else class="space-y-6">
      <section
        v-for="group in filteredGroups"
        :key="group.id"
        class="overflow-hidden rounded-lg border border-gray-200 bg-white dark:border-dark-700 dark:bg-dark-800"
      >
        <div class="flex flex-col gap-3 border-b border-gray-200 p-4 dark:border-dark-700 md:flex-row md:items-center md:justify-between">
          <div>
            <div class="flex flex-wrap items-center gap-2">
              <h2 class="text-lg font-semibold text-gray-900 dark:text-white">{{ group.name }}</h2>
              <span class="rounded-md bg-gray-100 px-2 py-0.5 text-xs font-medium uppercase text-gray-600 dark:bg-dark-700 dark:text-gray-300">
                {{ group.platform }}
              </span>
            </div>
            <p class="mt-1 text-sm text-gray-500 dark:text-gray-400">
              有效倍率 {{ formatRate(group.effective_rate_multiplier) }}，{{ group.models.length }} 个模型
            </p>
          </div>
        </div>

        <div class="overflow-x-auto">
          <table class="min-w-full divide-y divide-gray-200 text-sm dark:divide-dark-700">
            <thead class="bg-gray-50 dark:bg-dark-900/60">
              <tr>
                <th class="whitespace-nowrap px-4 py-3 text-left font-medium text-gray-500 dark:text-gray-400">模型</th>
                <th class="whitespace-nowrap px-4 py-3 text-left font-medium text-gray-500 dark:text-gray-400">计费单位与单价</th>
                <template v-if="hasTokenModels(group)">
                <th class="whitespace-nowrap px-4 py-3 text-right font-medium text-gray-500 dark:text-gray-400">输入</th>
                <th class="whitespace-nowrap px-4 py-3 text-right font-medium text-gray-500 dark:text-gray-400">输出</th>
                <th class="whitespace-nowrap px-4 py-3 text-right font-medium text-gray-500 dark:text-gray-400">缓存写入</th>
                <th class="whitespace-nowrap px-4 py-3 text-right font-medium text-gray-500 dark:text-gray-400">缓存读取</th>
                <th class="whitespace-nowrap px-4 py-3 text-right font-medium text-gray-500 dark:text-gray-400">优先输入</th>
                <th class="whitespace-nowrap px-4 py-3 text-right font-medium text-gray-500 dark:text-gray-400">优先输出</th>
                <template v-if="hasImageInputPrices(group)">
                <th class="whitespace-nowrap px-4 py-3 text-right font-medium text-gray-500 dark:text-gray-400">图片输入</th>
                <th class="whitespace-nowrap px-4 py-3 text-right font-medium text-gray-500 dark:text-gray-400">缓存图片输入</th>
                </template>
                <th class="whitespace-nowrap px-4 py-3 text-right font-medium text-gray-500 dark:text-gray-400">图片输出</th>
                </template>
              </tr>
            </thead>
            <tbody class="divide-y divide-gray-100 dark:divide-dark-700">
              <tr v-for="model in group.models" :key="model.id" class="hover:bg-gray-50 dark:hover:bg-dark-700/40">
                <td class="max-w-xs px-4 py-3">
                  <div class="font-mono text-sm font-medium text-gray-900 dark:text-white">{{ model.id }}</div>
                  <div v-if="model.source" class="mt-0.5 text-xs text-gray-500 dark:text-gray-400">{{ model.source }}</div>
                </td>
                <td v-if="isUnitBilling(model)" :colspan="hasTokenModels(group) ? (hasImageInputPrices(group) ? 10 : 8) : 1" class="px-4 py-3 text-gray-700 dark:text-gray-200">
                  <div v-if="model.billing_mode === 'duration'" class="flex flex-wrap gap-x-5 gap-y-2 tabular-nums">
                    <span v-for="direction in durationDirections" :key="direction.field">
                      {{ t(`modelManagement.${direction.label}`) }}：{{ model[direction.field] == null ? t('modelManagement.unpriced') : formatUnitPrice(model, model[direction.field]!) }}
                    </span>
                  </div>
                  <template v-else>
                  <div v-if="model.price_unit === 'video_io_second' && model.pricing_available" class="space-y-1 tabular-nums">
                    <div v-for="tier in model.tiers" :key="tier.label" class="flex flex-wrap gap-x-4">
                      <span class="w-14 font-medium">{{ tier.label }}</span>
                      <span v-for="field in videoRateFields(tier)" :key="field">
                        {{ t(`modelManagement.${videoRateLabel(tier, field)}`) }} {{ formatUnitPrice(model, tier[field]!) }}
                      </span>
                    </div>
                  </div>
                  <div v-else class="flex flex-wrap gap-x-5 gap-y-2 tabular-nums">
                    <span v-if="model.unit_price != null">默认：{{ formatUnitPrice(model, model.unit_price) }}</span>
                    <span v-for="(tier, index) in model.tiers ?? []" :key="`${tier.label}-${index}`">
                      {{ formatTierLabel(tier) }}：{{ formatUnitPrice(model, tier.unit_price) }}
                    </span>
                    <span v-if="!model.pricing_available">未配置价格 · {{ unitLabel(model) }}</span>
                  </div>
                  <p v-if="model.unit_price == null && model.pricing_available" class="mt-1 text-xs text-gray-500 dark:text-gray-400">仅已配置档位可用</p>
                  </template>
                </td>
                <template v-else>
                <td class="whitespace-nowrap px-4 py-3 text-gray-500 dark:text-gray-400">
                  <div>✦ / 1M tokens<span v-if="model.token_tiers?.length"> · 输入 ≤ {{ model.token_tiers[0].above_input_tokens.toLocaleString('zh-CN') }}</span></div>
                  <div v-if="model.off_peak_multiplier" class="mt-1 text-xs">
                    表中为忙时价，闲时乘 {{ model.off_peak_multiplier }}。按响应完成时间计算。<br />
                    北京时间周一至周五 09:00–12:00、14:00–18:00 为忙时，节假日除外。
                  </div>
                  <div v-if="model.thinking_output_price_per_million != null">思考输出 {{ formatPrice(model, model.thinking_output_price_per_million) }}</div>
                  <div v-if="model.cache_write_1h_price_per_million != null">1 小时缓存写入 {{ formatPrice(model, model.cache_write_1h_price_per_million) }}</div>
                  <div v-if="model.explicit_cache_read_price_per_million != null">显式缓存读取 {{ formatPrice(model, model.explicit_cache_read_price_per_million) }}</div>
                  <details v-if="model.token_tiers?.length" class="mt-1 text-xs">
                    <summary class="cursor-pointer text-primary-600">更多输入档位（整次按所在档计费）</summary>
                    <div v-for="(tier, i) in model.token_tiers" :key="tier.above_input_tokens" class="mt-2">
                      <div class="font-medium">{{ tier.above_input_tokens.toLocaleString('zh-CN') }} &lt; 输入<span v-if="model.token_tiers[i + 1]"> ≤ {{ model.token_tiers[i + 1].above_input_tokens.toLocaleString('zh-CN') }}</span></div>
                      <div>输入 {{ formatPrice(model, tier.input_price_per_million) }} · 输出 {{ formatPrice(model, tier.output_price_per_million) }}</div>
                      <div v-if="tier.thinking_output_price_per_million != null">思考输出 {{ formatPrice(model, tier.thinking_output_price_per_million) }}</div>
                      <div v-if="tier.cache_read_price_per_million != null">缓存读取 {{ formatPrice(model, tier.cache_read_price_per_million) }}</div>
                      <div v-if="tier.cache_write_price_per_million != null">缓存写入 {{ formatPrice(model, tier.cache_write_price_per_million) }}</div>
                      <div v-if="tier.explicit_cache_read_price_per_million != null">显式缓存读取 {{ formatPrice(model, tier.explicit_cache_read_price_per_million) }}</div>
                    </div>
                  </details>
                </td>
                <td class="whitespace-nowrap px-4 py-3 text-right tabular-nums text-gray-700 dark:text-gray-200">{{ formatPrice(model, model.input_price_per_million) }}</td>
                <td class="whitespace-nowrap px-4 py-3 text-right tabular-nums text-gray-700 dark:text-gray-200">{{ formatPrice(model, model.output_price_per_million) }}</td>
                <td class="whitespace-nowrap px-4 py-3 text-right tabular-nums text-gray-700 dark:text-gray-200">{{ formatPrice(model, model.cache_write_price_per_million) }}</td>
                <td class="whitespace-nowrap px-4 py-3 text-right tabular-nums text-gray-700 dark:text-gray-200">{{ formatPrice(model, model.cache_read_price_per_million) }}</td>
                <td class="whitespace-nowrap px-4 py-3 text-right tabular-nums text-gray-700 dark:text-gray-200">{{ formatPrice(model, model.priority_input_price_per_million) }}</td>
                <td class="whitespace-nowrap px-4 py-3 text-right tabular-nums text-gray-700 dark:text-gray-200">{{ formatPrice(model, model.priority_output_price_per_million) }}</td>
                <template v-if="hasImageInputPrices(group)">
                <td class="whitespace-nowrap px-4 py-3 text-right tabular-nums text-gray-700 dark:text-gray-200">{{ formatPrice(model, model.image_input_price_per_million) }}</td>
                <td class="whitespace-nowrap px-4 py-3 text-right tabular-nums text-gray-700 dark:text-gray-200">{{ formatPrice(model, model.cached_image_input_price_per_million) }}</td>
                </template>
                <td class="whitespace-nowrap px-4 py-3 text-right tabular-nums text-gray-700 dark:text-gray-200">{{ formatPrice(model, model.image_output_price_per_million) }}</td>
                </template>
              </tr>
            </tbody>
          </table>
        </div>
      </section>
      </div>
    </div>
  </AppLayout>
</template>

<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'

import { modelPricingAPI, type AvailableModelPricingGroup, type AvailableModelPricingModel } from '@/api/modelPricing'
import AppLayout from '@/components/layout/AppLayout.vue'
import Icon from '@/components/icons/Icon.vue'
import { extractApiErrorMessage } from '@/utils/apiError'
import { formatCredits } from '@/utils/credits'
import { formatMultiplier } from '@/utils/formatters'
import { videoRateFields, videoRateLabel } from '@/utils/videoPricing'

const { t } = useI18n()
const durationDirections = [
  { field: 'input_audio_price_per_second', label: 'durationInputAudio' },
  { field: 'output_audio_price_per_second', label: 'durationOutputAudio' },
  { field: 'output_video_price_per_second', label: 'durationOutputVideo' }
] as const
const groups = ref<AvailableModelPricingGroup[]>([])
const loading = ref(false)
const error = ref('')
const selectedGroupId = ref<number | 'all'>('all')
const searchQuery = ref('')

const activeFilterClass = 'bg-primary-600 text-white shadow-sm'
const idleFilterClass = 'bg-gray-100 text-gray-700 hover:bg-gray-200 dark:bg-dark-700 dark:text-gray-200 dark:hover:bg-dark-600'

const totalModels = computed(() => groups.value.reduce((total, group) => total + group.models.length, 0))

const filteredGroups = computed(() => {
  const query = searchQuery.value.toLowerCase()
  return groups.value
    .filter((group) => selectedGroupId.value === 'all' || group.id === selectedGroupId.value)
    .map((group) => ({
      ...group,
      models: query
        ? group.models.filter((model) => model.id.toLowerCase().includes(query))
        : group.models
    }))
    .filter((group) => group.models.length > 0)
})

function formatRate(value: number): string {
  return Number.isFinite(value) && value >= 0 ? `${formatMultiplier(value)}x` : '—'
}

function isUnitBilling(model: AvailableModelPricingModel): boolean {
  return !!model.billing_mode && model.billing_mode !== 'token'
}

function hasTokenModels(group: AvailableModelPricingGroup): boolean {
  return group.models.some((model) => !isUnitBilling(model))
}

function hasImageInputPrices(group: AvailableModelPricingGroup): boolean {
  return group.models.some((model) => !isUnitBilling(model) && (
    model.image_input_price_per_million != null || model.cached_image_input_price_per_million != null
  ))
}

function unitLabel(model: AvailableModelPricingModel): string {
  if (model.billing_mode === 'duration' || model.price_unit === 'video_io_second') return t('modelManagement.units.second')
  const labels: Record<string, string> = {
    second: '秒', character: '字符', image: '张', request: '次', audio_unit: '音频单位'
  }
  return labels[model.price_unit ?? ''] ?? '单位'
}

function formatUnitPrice(model: AvailableModelPricingModel, value: number): string {
  return `${new Intl.NumberFormat('zh-CN', { maximumSignificantDigits: 8 }).format(value)} ✦ / ${unitLabel(model)}`
}

function formatTierLabel(tier: NonNullable<AvailableModelPricingModel['tiers']>[number]): string {
  return tier.label || `${tier.min_tokens ?? 0}–${tier.max_tokens ?? '∞'} tokens`
}

function formatPrice(model: AvailableModelPricingModel, value: number | undefined): string {
  if (!model.pricing_available || value == null) {
    return '暂无'
  }
  if (value > 0 && value < 0.0001) {
    return `${new Intl.NumberFormat('zh-CN', { maximumSignificantDigits: 8 }).format(value)} ✦`
  }
  return formatCredits(value, { fractionDigits: 4 })
}

async function loadPricing() {
  loading.value = true
  error.value = ''
  try {
    const data = await modelPricingAPI.getAvailable()
    groups.value = data.groups ?? []
  } catch (err) {
    error.value = extractApiErrorMessage(err, '价格加载失败，请稍后重试')
  } finally {
    loading.value = false
  }
}

onMounted(loadPricing)
</script>
