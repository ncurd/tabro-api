// Aliyun is a provider in the account form. Its two gateway protocols use
// distinct existing platform and group IDs, including for older accounts.
export type AliyunMode = 'openai' | 'dashscope'
const qianwenBeijingHost = 'https://cn-beijing.maas.qianwenaiapi.com'
// Existing DashScope accounts with no stored URL still use this gateway fallback.
export const aliyunSharedHost = 'https://dashscope.aliyuncs.com'

// https://platform.qianwenai.com/docs/developer-guides/getting-started/regions
// The regional API key selects the workspace. The original bare host is Beijing.
export function qianwenRegion(host: string): string | undefined {
  if (host === 'maas.qianwenaiapi.com') return 'cn-beijing'
  return /^(cn-beijing|ap-southeast-1|eu-central-1|ap-northeast-1|cn-hongkong|us-east-1)\.maas\.qianwenaiapi\.com$/.exec(host)?.[1]
}

export function isAliyunBaseUrl(baseUrl?: string): boolean {
  if (!baseUrl) return false
  try {
    const url = new URL(baseUrl)
    return ['https:', 'http:'].includes(url.protocol) && !url.username && !url.password
      && (!!qianwenRegion(url.hostname) || url.hostname === 'token-plan.maas.qianwenaiapi.com'
        || /^(?:[a-z0-9-]+\.)*(?:dashscope(?:-intl|-us)?|maas)\.aliyuncs\.(?:com|cn)$/.test(url.hostname))
  } catch { return false }
}

export function aliyunAccountMode(account?: {
  platform: string
  type: string
  credentials?: Record<string, unknown>
} | null): AliyunMode | undefined {
  if (account?.type !== 'apikey') return
  if (account.platform === 'dashscope') return 'dashscope'
  if (account.platform === 'openai' && isAliyunBaseUrl(String(account.credentials?.base_url ?? ''))) return 'openai'
}

// Accept the three documented ways of pasting a Beijing endpoint. A protocol
// switch must never retain the previous protocol's path or switch regions.
export function aliyunEndpoint(mode: AliyunMode, value = ''): string | undefined {
  const raw = value.trim() || qianwenBeijingHost
  if (!isAliyunBaseUrl(raw) || /[?#]/.test(raw)) return
  const url = new URL(raw)
  if (url.protocol !== 'https:' || url.port) return
  const path = url.pathname.replace(/\/+$/, '')
  const subscription = /^(coding(-intl)?\.|token-plan\.)/.test(url.hostname)
  if (subscription) {
    if (mode !== 'openai') return
    const suffix = url.hostname.startsWith('coding') ? '/v1' : '/compatible-mode/v1'
    return path === '' || path === suffix ? url.origin + suffix : undefined
  }
  if (!['', '/api/v1', '/compatible-mode/v1'].includes(path)) return
  return mode === 'openai' ? url.origin + '/compatible-mode/v1' : url.origin
}

// Show the documented HTTP URL in the form. Native credentials store the
// origin so the gateway can choose the HTTP or WebSocket route per request.
export function aliyunFormUrl(mode: AliyunMode, value = ''): string {
  const endpoint = aliyunEndpoint(mode, value)
  if (mode === 'dashscope' && endpoint === qianwenBeijingHost) return endpoint + '/api/v1'
  return endpoint ?? value
}

export function dashScopeEndpointCapabilities(baseUrl: string) {
  // Keep custom media proxies working without advertising text/image adapters
  // that depend on an official Beijing host.
  const mediaOnly = { native: false, workspace: !!baseUrl && !isAliyunBaseUrl(baseUrl), beijingWorkspace: false }
  try {
    const url = new URL(baseUrl || aliyunSharedHost)
    if (url.protocol !== 'https:' || url.username || url.password || url.port || /[?#]/.test(baseUrl)
        || !/^\/(?:api\/v1\/?)?$/.test(url.pathname)) return mediaOnly
    const region = qianwenRegion(url.hostname)
    if (region) {
      const beijing = region === 'cn-beijing'
      return { native: beijing, workspace: true, beijingWorkspace: beijing }
    }
    const match = /^([a-z0-9-]+)\.([a-z0-9-]+)\.maas\.aliyuncs\.(?:com|cn)$/.exec(url.hostname)
    const workspace = !!match && !['trial', 'token-plan'].includes(match[1])
    const beijing = match?.[2] === 'cn-beijing' && match[1] !== 'token-plan'
    return {
      native: beijing || /^dashscope\.aliyuncs\.(?:com|cn)$/.test(url.hostname),
      workspace: workspace || mediaOnly.workspace,
      beijingWorkspace: beijing && workspace
    }
  } catch { return mediaOnly }
}
