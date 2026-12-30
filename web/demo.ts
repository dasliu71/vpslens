// This module is tree-shaken from production builds.
import { language } from './language'
const cn = language === 'zh'
const labels = cn ? ['电信', '联通', '移动', '本地服务'] : ['East', 'North', 'West', 'Web']
const probes = Object.fromEntries(
  labels.map((n, i) => [(i === 3 ? 'tcp/' : 'icmp/') + n, [42.8, 76.3, 54.1, 0.24][i]]),
)
const names = ['Aurora', 'Birch', 'Cedar']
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
  const idx = Math.max(0, names.indexOf(query.get('node') || ''))
  const scale = [1, 1.22, 1.43][idx]
  const series = Object.fromEntries(
    Object.keys(metrics).map((k, i) => [
      k,
      {
        Values: Array.from({ length: 96 }, (_, j) => wave(metrics[k] * scale, j, i)),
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
      Targets: Object.fromEntries(Object.keys(probes).map((k) => [k, 'demo-' + k])),
      Arch: 'amd64',
      Cores: 2,
      CPU: 'Virtual CPU',
      Kernel: '6.x',
      RAM: 2147483648,
      Disk: 64000000000,
      TraceCount: 3,
    },
    CanTrace: false,
  }
  switch (url.pathname) {
    case '/api/live':
      return names.map((Name, i) => {
        const scale = [1, 1.22, 1.43][i]
        const scaled = (obj: Record<string, number>) =>
          Object.fromEntries(Object.entries(obj).map(([k, v]) => [k, v * scale]))
        return {
          ...node,
          Name,
          Live: scaled(metrics),
          Probes: scaled(probes),
          At: Math.floor(Date.now() / 1000),
          Region: ['Lab A', 'Lab B', 'Lab C'][i],
          Role: i ? '' : node.Role,
          Country: '',
          Price: ['$6/mo', '$8/mo', '$5/mo'][i],
        }
      })
    case '/api/compare': {
      const key = query.get('metric') || '',
        peak = query.get('peak') === '1',
        days = Number(query.get('days') || 1)
      const service = key.includes('/'),
        base = metrics[key] || 1
      return names.map((Node, i) => {
        const N = (days === 30 && i === 2 ? 18 : days) * (peak ? 180 : 1440)
        const center = base * (service && peak ? [1.36, 1.21, 1.51] : [1, 1.22, 1.43])[i]
        const P95 =
          center *
          (service && peak ? [1.96, 1.09, 1.37] : [1.15, 1.18, 1.14])[i] *
          (1 + (days === 30 ? 0.025 : days === 7 ? 0.01 : 0))
        const Failed = service
          ? Math.floor(N * (peak ? [0.023, 0.002, 0.009] : [0.003, 0.001, 0.002])[i])
          : 0
        return {
          Node,
          N,
          Failed,
          Median: center,
          P95,
          Trend: Array.from({ length: 48 }, (_, k) => {
            const x = k + days + i * 7
            return (
              center * (1 + 0.033 * Math.sin(1.45 * x) + 0.028 * Math.cos(0.56 * x)) +
              (P95 - center) * Math.pow(Math.max(0, Math.sin(0.51 * x)), 6)
            )
          }),
        }
      })
    }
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
          ExpiryDays: [14, 8, 21][idx],
          Limit: 1e12,
          Used: 375e9 * scale,
          Upload: 280e9 * scale,
          Download: 95e9 * scale,
          Minutes: 23040,
          Expected: 23040,
          Forecast: 703e9 * scale,
        },
      }
    case '/api/routes':
      return Array.from({ length: query.has('history') ? 30 : 1 }, (_, d) =>
        labels.slice(0, 3).map((Label, i) => ({
          Label,
          Family: 'IPv4',
          At: now - 3600 - d * 86400,
          Reached: i !== 2,
          Alternate: i === 1 ? 'icmp-reached' : i === 2 ? 'icmp-unconfirmed' : '',
          Confidence: '有限',
          Path: ['AS64496', 'AS64497', 'AS64498'][(i + idx) % 3],
          Visible: 2,
          Hops: [
            { TTL: 1, AS: 64496 + ((i + idx) % 3), Address: '192.0.2.0/24', MS: 2.3 },
            { TTL: 2 },
            { TTL: 3, Address: '198.51.100.0/24', MS: i ? 76 : 42, AS: 64496 + i },
            ...(i === 2 ? [{ TTL: 4 }] : []),
          ],
        })),
      ).flat()
    case '/api/quality-snapshot':
      return {schema:1,at:now,series:[4,6].map((family,i)=>({label:'Synthetic target',region:'Example East',carrier:'Carrier A',family,kind:'tcp',generation:'demo-'+family,summary:{planned:288,observed:260-i*10,success:250-i*10,failed:10,missing:28+i*10,p50:143+i*12,p95:188+i*10},history:[{at:now,status:'ok',ms:144+i*12}]})),routes:[{label:'Synthetic target',region:'Example East',carrier:'Carrier A',family:4,kind:'route',generation:'demo-route',history:[{at:now,status:'unconfirmed',hops:[{ttl:1,asn:64500,ms:3.1,loss:0}]}]}],external:[{at:now,family:4,kind:'bgp',label:'Example RIS',status:'observed',summary:'Synthetic AS64500',paths:[{path:[64501,64500],count:1}],observed_paths:1}],host:[{at:now,steal:0.2,load:0.1}]}
    case '/api/health/full': {
      const run = {ID:'demo-network-check',Started:now-1800,Updated:now-1760,Ended:now-1760,Stage:3,Done:24,Total:24,Bytes:65536,State:'complete'}
      if (query.has('history')) return [{ID:run.ID,State:run.State,Started:run.Started,Ended:run.Ended,WireBytes:run.Bytes}]
      return {Ready:false,Run:run,...(query.has('report') ? {Evidence:[
        {Stage:1,Slot:'local',Local:{MTU:1500,Congestion:'bbr'}},
        {Stage:2,Slot:'JX/telecom',Latency:{Province:'JX',Carrier:'telecom',Stats:{Median:151,P95:165,Valid:20,Attempts:20}}},
        {Stage:3,Slot:'JX/telecom/tcp',Route:{Province:'JX',Carrier:'telecom',Protocol:'tcp',Status:'unconfirmed',Visible:3,Quality:{Transit:'AS4134',Raw:'CN2GIA',Line:'CN2GIA',EntryTTL:2,EntryAS:4809,Approximate:false}}},
      ]}: {})}
    }
    case '/api/events':
      return []
    case '/api/history': {
      const metric = query.get('metric') || 'cpu',
        base = (metrics[metric] || 1) * scale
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
