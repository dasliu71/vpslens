import { api, median, type Speed } from './client'
import { language } from './language'
export const t = (cn: string, en: string) => (language === 'zh' ? cn : en)
type Phase = 'down' | 'up' | 'ping'
export const phaseLabel = (p: string) =>
  p === 'up' ? t('上传', 'Upload') : p === 'down' ? t('下载', 'Download') : t('响应', 'Response')
export function diagnostic(code: string) {
  const [phase, status] = code.split('/')
  const hint: Record<string, string> = {
    timeout: t('超时，请检查网络后重试', 'Timed out. Check the network and retry.'),
    network: t(
      '网络连接失败，请检查 HTTPS、转发与跨域设置',
      'Network error. Check HTTPS, proxy and CORS.',
    ),
    route: t('返回了网页，请检查测速入口转发', 'Unexpected HTML. Check the measurement route.'),
    length: t(
      '数据长度不符，请检查代理缓存或内容变换',
      'Size mismatch. Check proxy caching and transforms.',
    ),
    '400': t('请检查反代是否完整转发请求体', 'Check upload forwarding.'),
    '401': t('测速凭证无效，请检查时钟与请求头', 'Check clock and ticket forwarding.'),
    '403': t('请求被拒绝，请检查入口访问策略', 'Access denied. Check access rules.'),
    '404': t('请检查 /measure 或 /api/measure 转发', 'Check /measure or /api/measure routing.'),
    '413': t('上传被限，请检查请求体上限', 'Check the proxy body limit.'),
    '429': t('已达流量、并发或频率上限，稍后重试', 'Transfer, concurrency or request limit. Try later.'),
  }
  return (
    phaseLabel(phase) +
    ' · ' +
    (/^\d+$/.test(status) ? 'HTTP ' + status + ' · ' : '') +
    (hint[status] || t('测速服务异常', 'Measurement unavailable'))
  )
}
export async function measureNode(
  node: string,
  mode: string,
  network: string,
  path: string,
  batch: string,
  stop: AbortSignal,
  progress: (text: string) => void,
  onlyUpload = false,
): Promise<Speed> {
  const ticket = await api<{ Endpoint: string; Token: string }>(
    '/api/ticket?node=' + encodeURIComponent(node),
    {},
  ).catch(() => {
    throw Error(
      t('获取测速凭证失败，请检查登录和入口转发', 'Could not get test ticket. Check login and routing.'),
    )
  })
  let endpoint = ticket.Endpoint
  async function transfer(size = 0, upload?: Uint8Array<ArrayBuffer>) {
    if (stop.aborted) throw Error('abort')
    const ctl = new AbortController(),
      abort = () => ctl.abort()
    stop.addEventListener('abort', abort)
    const timer = setTimeout(abort, size || upload ? 22000 : 4500)
    try {
      const begin = performance.now()
      const r = await fetch(endpoint + '?bytes=' + size + '&upload=' + (upload?.byteLength ?? 0), {
        signal: ctl.signal,
        method: 'POST',
        credentials: 'same-origin',
        redirect: 'error',
        cache: 'no-store',
        headers: { 'X-Measure': ticket.Token, 'Content-Type': 'application/octet-stream' },
        body: upload,
      })
      if (!r.ok) throw Error(String(r.status))
      if (r.headers.get('Content-Type')?.includes('text/html')) throw Error('route')
      const b = await r.arrayBuffer()
      const ack = r.headers.get('X-Received-Bytes')
      if (
        b.byteLength !== size ||
        (!size && r.status !== 204) ||
        (upload && ack !== String(upload.byteLength))
      )
        throw Error('length')
      return Math.max(0.01, performance.now() - begin)
    } catch (e) {
      if (ctl.signal.aborted) throw Error(stop.aborted ? 'abort' : 'timeout')
      if (e instanceof TypeError) throw Error('network')
      throw e
    } finally {
      clearTimeout(timer)
      stop.removeEventListener('abort', abort)
    }
  }
  const samples: number[] = [],
    diff: number[] = [],
    down: number[] = [],
    up: number[] = [],
    loaded: number[] = []
  let errors = 0,
    prev: number | null = null,
    failure = ''
  const attempts = onlyUpload ? 1 : mode === 'deep' ? 12 : 5
  const cause = (e: unknown) => (e instanceof Error ? e.message : 'network')
  for (let i = 0; i < attempts && !stop.aborted; i++) {
    progress(phaseLabel('ping') + ' ' + (i + 1) + ' / ' + attempts)
    try {
      let ms: number
      try {
        ms = await transfer()
      } catch (e) {
        if (
          samples.length ||
          endpoint !== '/measure' ||
          !['404', '405', 'route', 'network'].includes(cause(e))
        )
          throw e
        endpoint = '/api/measure'
        ms = await transfer()
      }
      samples.push(ms)
      if (prev != null) diff.push(Math.abs(ms - prev))
      prev = ms
    } catch (e) {
      errors++
      prev = null
      failure = 'ping/' + cause(e)
      if (!['network', 'timeout'].includes(cause(e))) break
    }
  }
  if (samples.length && (failure === 'ping/network' || failure === 'ping/timeout')) failure = ''
  const rounds = mode === 'deep' ? 3 : mode === 'standard' ? 1 : 0
  if (samples.length && !failure)
    for (let j = 0; j < rounds && !stop.aborted; j++) {
      const bytes = onlyUpload ? 524288 : (mode === 'deep' ? 2 : 1) * 1048576
      if (!onlyUpload) {
        progress(phaseLabel('down') + ' ' + (j + 1) + ' / ' + rounds)
        try {
          const [elapsed, latency] = await Promise.all([
            transfer(bytes * 4),
            transfer().catch(() => null),
          ])
          down.push((bytes * 4 * 8) / (elapsed * 1000))
          if (latency != null) loaded.push(latency)
        } catch (e) {
          failure = 'down/' + cause(e)
        }
      }
      if (stop.aborted || failure.endsWith('/429')) break
      progress(phaseLabel('up') + ' ' + (j + 1) + ' / ' + rounds)
      const buf = new Uint8Array(bytes)
      for (let off = 0; off < bytes; off += 65536) crypto.getRandomValues(buf.subarray(off, off + 65536))
      try {
        up.push((bytes * 8) / ((await transfer(0, buf)) * 1000))
      } catch (e) {
        failure = 'up/' + cause(e)
      }
      if (failure) break
    }
  if (stop.aborted) throw Error('abort')
  return {
    Node: node,
    At: Math.floor(Date.now() / 1000),
    Path: path,
    Network: network,
    Mode: mode,
    Batch: batch,
    Latency: median(samples),
    Loaded: median(loaded),
    Jitter: diff.length ? diff.reduce((a, b) => a + b, 0) / diff.length : null,
    Down: median(down),
    Up: median(up),
    Attempts: errors + samples.length,
    Errors: errors,
    Failure: failure,
  }
}
