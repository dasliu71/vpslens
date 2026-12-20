import { sample } from './demo'
export const demo = __DEMO__
import { tr, language, changeLanguage, eventText } from './language'
export type Device = {
  Name: string
  Uptime: number
  At: number
  Live: Record<string, number | null> | null
  Checked: number
  Probes: Record<string, number | null> | null
  Online: boolean
  CanTrace: boolean
  Tracing?: boolean
  CanSpeed: boolean
  Role?: string
  Country?: string
  Bandwidth?: string
  AutoRenew?: boolean
  Usage?: import('./usage').Usage
  Price: string
  Region: string
  Unavailable: string[] | null
  Info: {
    Targets?: Record<string, string>
    CPU: string
    Kernel: string
    Arch: string
    RAM: number
    Disk: number
    Cores: number
    TraceCount: number
  }
}
export type Speed = {
  Node: string
  Network: string
  Path: string
  Mode: string
  Batch: string
  At: number
  Latency: number | null
  Jitter: number | null
  Down: number | null
  Up: number | null
  Loaded: number | null
  Failure?: string
  Errors: number
  Attempts: number
}
export type RouteEvidence = {Foreign:string;International:string;Entrance:string;Access:string;Source:string;Revision:string;MeasuredAt:number;Conflict:boolean}
export type Quality = {Transit:string;Raw:string;Line:string;EntryTTL:number;EntryAS:number;Approximate:boolean}
export type Route = {
  Quality?: Quality
  Details?: RouteEvidence
  LegacyEvidence?: {Source:string; Revision:string}
  Reinterpretation?: {InterpretedAt:number; Details:RouteEvidence}
 Attempts?: { Method:string; Reached:boolean; At:number; Visible:number; Status:string }[]
  Alternate?: 'icmp-reached' | 'icmp-unavailable' | 'icmp-unconfirmed'
  TCPAt?: number
  TCPMS?: number
  Label: string
  Reached: boolean
  Family: string
  Error: string
  At: number
  Segment?: string
  Tail?: string
  CN2Prefixes?: number
  Conflict?: boolean
  Visible?: number
  Repeat?: number
  Confidence: string
  Path: string
  Hops: {
    Address: string
    MS: number | null
    Evidence?: string
    Carrier: string
    AS: number
    TTL: number
  }[]
}
export const stamp = (s: number) =>
  s
    ? new Date(s * 1000).toLocaleString(language === 'en' ? 'en-GB' : 'zh-CN', {
        month: 'numeric',
        day: 'numeric',
        hour: '2-digit',
        minute: '2-digit',
        hour12: false,
      })
    : tr('未记录')
export const pathNames: Record<string, string> = {
  unknown: tr('路径未确认'),
  direct: tr('直连 · 自报'),
  proxy: tr('经代理 · 自报'),
}
export const modeNames: Record<string, string> = {
  quick: language === 'zh' ? '仅测延迟' : 'Latency only',
  standard: tr('标准测速'),
  deep: tr('深度测速'),
}
export const val = (n?: number | null, digits = 1) =>
  n == null ? '—' : String(Number(n.toFixed(digits)))
export async function api<T>(path: string, payload?: unknown): Promise<T> {
  if (__DEMO__) return sample(path) as T
  const c = new AbortController(),
    tid = setTimeout(() => c.abort(), 20000)
  try {
    const r = await fetch(path, {
      signal: c.signal,
      cache: 'no-store',
      redirect: 'error',
      ...(payload === undefined
        ? {}
        : {
            method: 'POST',
            headers: { 'X-VPSLens': '1', 'Content-Type': 'application/json' },
            body: JSON.stringify(payload),
          }),
    })
    if(r.status===422 && path.startsWith('/api/health?')) throw Error(language==='zh'?'无匹配目标，请检查目录、地址族、DNS 和运营商。未占用冷却。':'No matching targets. Check catalog, IP family, DNS and carrier. No cooldown used.')
    if (r.status === 401) window.dispatchEvent(new Event('locked'))
    if (!r.ok)
      throw Error(
        r.status === 409 && path.startsWith('/api/health?') && (payload as {RetryOf?:string}|undefined)?.RetryOf
          ? (language === 'en' ? 'Catalog or targets changed; confirm before starting a new check' : '目录或目标已经变更，请先确认后重新发起')
          : r.status === 409 && path.startsWith('/api/routes?')
          ? tr('已有回程检测正在进行，结果将自动更新')
          : r.status === 429
            ? tr('请求过于频繁，请稍后重试')
            : r.status === 401
              ? tr('登录密钥无效或已失效')
              : r.status === 422
                ? tr('该节点尚未配置此功能')
                : tr('请求失败 · ') + r.status,
      )
    if (r.status === 204 || r.status === 202) return undefined as T
    return await r.json()
  } finally {
    clearTimeout(tid)
  }
}
export const median = (values: number[]) => {
  const a = values.slice().sort((a, b) => a - b)
  return a.length ? (a[Math.floor((a.length - 1) / 2)] + a[Math.floor(a.length / 2)]) / 2 : null
}
