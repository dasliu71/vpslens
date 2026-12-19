// This module is tree-shaken from production builds.
import { language } from './language'
const cn = language === 'zh'
const labels = cn ? ['电信', '联通', '移动', '本地服务'] : ['East', 'North', 'West', 'Web']
const probes = Object.fromEntries(
  labels.map((n, i) => [(i === 3 ? 'tcp/' : 'icmp/') + n, [42.8, 76.3, 54.1, 0.24][i]]),
)
const metrics: Record<string, number> = {
  cpu: 18.4,
  mem: 42.5,
  disk: 28.1,
  tx: 2540000,
  rx: 754600,
  ...probes,
}
function wave(base: number, i: number, j: number) {
  const t = i + j * 31
  return (
    base *
    (1 +
      0.035 * Math.sin(t * 0.4) +
      0.021 * Math.sin(t * 7.2) +
      0.027 * Math.cos(t * 1.93) +
      0.19 * Math.cos(t * 0.11) ** 18)
  )
}
export function sample(path: string) {
  const url = new URL(path, 'https://example.invalid'),
    query = url.searchParams
  const now = Math.floor(Date.now() / 60000) * 60
  const series = Object.fromEntries(
    Object.keys(metrics).map((k, i) => [
      k,
      {
        Values: Array.from({ length: 96 }, (_, j) => wave(metrics[k], j, i)),
        Failures: [],
        Attempts: 1440,
        Failed: 0,
        Streak: 0,
      },
    ]),
  )
  const node = {
    Name: 'Aurora',
    At: now,
    Checked: now,
    Uptime: 1581000,
    Probes: probes,
    Online: true,
    Live: metrics,
    Price: '$6/mo',
    Region: cn ? '演示节点' : 'Lab',
    Role: cn ? '主力' : 'Primary',
    Bandwidth: '1 Gbps',
    Country: 'US',
    Info: {
      Arch: 'amd64',
      Cores: 2,
      CPU: 'Virtual CPU',
      Kernel: '6.x',
      RAM: 2147483648,
      Disk: 64000000000,
      TraceCount: 3,
    },
    CanSpeed: false,
    CanTrace: false,
  }
  switch (url.pathname) {
    case '/api/live':
      return [node]
    case '/api/overview':
      return {
        From: now - 86340,
        To: now,
        Step: 900,
        Series: series,
        Usage: {
          From: now - 16 * 86400,
          Until: now + 14 * 86400,
          ResetDay: 1,
          Offset: 0,
          Mode: 'both',
          ExpiryDays: 14,
          Limit: 1e12,
          Used: 375e9,
          Upload: 280e9,
          Download: 95e9,
          Minutes: 23040,
          Expected: 23040,
          Forecast: 703e9,
        },
      }
    case '/api/routes':
      return labels.slice(0, 3).map((Label, i) => ({
        Label,
        Family: 'IPv4',
        At: now - 3600,
        Reached: i !== 1,
        Confidence: '有限',
        Path: ['AS64496', 'AS64497', 'AS64498'][i],
        Visible: 2,
        Hops: [
          { TTL: 1, AS: 64496 + i, Address: '192.0.2.0/24', MS: 2.3 },
          { TTL: 2, Address: '198.51.100.0/24', MS: i ? 76 : 42, AS: 64496 + i },
        ],
      }))
    case '/api/speeds':
      return [
        {
          Node: 'Aurora',
          Network: 'Wi-Fi',
          Mode: 'standard',
          Path: 'unknown',
          Batch: 'demo',
          At: now - 3600,
          Latency: 42.1,
          Down: 180.5,
          Up: 55.6,
          Attempts: 5,
          Errors: 0,
          Jitter: 1.2,
          Loaded: 58.2,
        },
      ]
    case '/api/events':
      return []
    case '/api/history': {
      const metric = query.get('metric') || 'cpu',
        base = metrics[metric] || 1
      const days: Record<string, number> = { '1h': 1 / 24, '24h': 1, '7d': 7, '30d': 30, '1y': 365 }
      const span = (days[query.get('range') || '24h'] ?? 1) * 86400,
        Step = span === 3600 ? 60 : span === 86400 ? 300 : span <= 30 * 86400 ? 3600 : 86400
      const stat = { P50: base, P95: base * 1.1, P99: base * 1.2 }
      return {
        From: now - span,
        To: now,
        Step,
        Points: Array.from({ length: span / Step }, (_, i) => ({
          T: now - span + (i + 1) * Step,
          V: wave(base, i, metric.length),
        })),
        Week: { ...stat, N: 10080, Attempts: 10080 },
        Month: { ...stat, N: 43200, Attempts: 43200 },
        Probe:
          metric.includes('/') && span <= 30 * 86400
            ? {
                Attempts: span / 60,
                Failed: 0,
                Mean: base,
                Minimum: base * 0.93,
                Maximum: base * 1.25,
                Jitter: base * 0.03,
              }
            : null,
      }
    }
    default:
      throw Error('Read-only demo')
  }
}
