<script setup lang="ts">
import { tr, language, changeLanguage, eventText } from './language'
import { computed, onUnmounted, ref, watch } from 'vue'
import { api, stamp, pathNames, modeNames, val, median, type Device, type Speed } from './client'
const props = defineProps<{ nodes: Device[]; node: string; all: boolean; speeds: Speed[] }>()
const emit = defineEmits<{ refresh: [] }>()
const available = computed(() => props.nodes.filter((n) => n.Online && n.CanSpeed))
const scope = ref(props.all ? '' : props.node),
  network = ref('Wi-Fi'),
  path = ref('unknown'),
  mode = ref('quick')
const plan = computed(() => available.value.filter((n) => !scope.value || n.Name === scope.value))
const history = computed(() =>
  props.speeds.filter((x) => !scope.value || x.Node === scope.value).slice(0, 12),
)
const mib = computed(() => (({ quick: 0, standard: 5, deep: 30 })[mode.value] ?? 0) * plan.value.length)
const status = ref(''),
  running = ref(false),
  problem = ref(''),
  armed = ref(false)
let controller: AbortController | undefined
const cancel = () => {
  controller?.abort()
}
watch(
  () => [scope.value, mode.value, network.value, path.value],
  () => {
    armed.value = false
  },
)
onUnmounted(cancel)
async function run() {
  if (running.value || !plan.value.length) return
  if (mib.value && !armed.value) {
    armed.value = true
    return
  }
  armed.value = false
  running.value = true
  problem.value = ''
  controller = new AbortController()
  const stop = controller.signal
  const batch = Array.from(crypto.getRandomValues(new Uint8Array(12)), (x) =>
    x.toString(16).padStart(2, '0'),
  ).join('')
  const list = plan.value.slice()
  const offset = crypto.getRandomValues(new Uint8Array(1))[0] % list.length
  list.push(...list.splice(0, offset))
  let complete = 0
  try {
    for (const n of list) {
      if (stop.aborted) break
      try {
        status.value = n.Name + tr(' · 准备检测')
        const t = await api<{ Endpoint: string; Token: string }>(
          '/api/ticket?node=' + encodeURIComponent(n.Name),
          {},
        )
        const measure = async (size = 0, upload?: Uint8Array<ArrayBuffer>) => {
          const c = new AbortController(),
            abort = () => c.abort(),
            timer = setTimeout(abort, size || upload ? 22000 : 4500)
          try {
            if (stop.aborted) throw Error()
            stop.addEventListener('abort', abort)
            const start = performance.now()
            const r = await fetch(t.Endpoint + '?bytes=' + size, {
              signal: c.signal,
              method: 'POST',
              credentials: 'omit',
              redirect: 'error',
              cache: 'no-store',
              headers: { 'X-Measure': t.Token, 'Content-Type': 'application/octet-stream' },
              body: upload,
            })
            if (!r.ok) throw Error(r.status === 429 ? tr('已达流量或频率限制') : tr('测速入口不可用'))
            const b = await r.arrayBuffer()
            if (b.byteLength !== size || (!size && r.status !== 204)) throw Error(tr('返回数据长度不符'))
            return Math.max(0.01, performance.now() - start)
          } finally {
            clearTimeout(timer)
            stop.removeEventListener('abort', abort)
          }
        }
        const samples: number[] = [],
          diff: number[] = [],
          up: number[] = [],
          down: number[] = [],
          loaded: number[] = []
        let errors = 0,
          prev: number | null = null
        const attempts = mode.value === 'deep' ? 12 : 5
        for (let i = 0; i < attempts && !stop.aborted; i++) {
          status.value = n.Name + tr(' · 响应 ') + (i + 1) + ' / ' + attempts
          try {
            const x = await measure()
            samples.push(x)
            if (prev != null) diff.push(Math.abs(x - prev))
            prev = x
          } catch (e) {
            if (e instanceof Error && e.message.includes(tr('限制'))) throw e
            errors++
            prev = null
          }
        }
        let transferError = ''
        const rounds = mode.value === 'deep' ? 3 : mode.value === 'standard' ? 1 : 0
        if (samples.length)
          for (let j = 0; j < rounds && !stop.aborted; j++) {
            const unit = mode.value === 'deep' ? 2 : 1,
              bytes = unit * 1048576
            try {
              status.value = n.Name + tr(' · 下载 ') + (j + 1) + ' / ' + rounds
              const stream = measure(bytes * 4)
              const probe = measure().catch(() => null)
              const [ms, latency] = await Promise.all([stream, probe])
              down.push((bytes * 4 * 8) / (ms * 1000))
              if (latency != null) loaded.push(latency)
              status.value = n.Name + tr(' · 上传 ') + (j + 1) + ' / ' + rounds
              const buf = new Uint8Array(bytes)
              for (let i = 0; i < bytes; i += 65536) crypto.getRandomValues(buf.subarray(i, i + 65536))
              up.push((bytes * 8) / ((await measure(0, buf)) * 1000))
            } catch (e) {
              transferError = e instanceof Error ? e.message : tr('传输失败')
              break
            }
          }
        if (stop.aborted) break
        const result: Speed = {
          Node: n.Name,
          At: 0,
          Path: path.value,
          Network: network.value,
          Mode: mode.value,
          Batch: batch,
          Latency: median(samples),
          Loaded: median(loaded),
          Jitter: diff.length ? diff.reduce((a, b) => a + b, 0) / diff.length : null,
          Down: median(down),
          Up: median(up),
          Attempts: attempts,
          Errors: errors,
        }
        await api('/api/speeds', result)
        if (transferError || !samples.length)
          throw Error(transferError || tr('请求均失败，请检查测速入口'))
        complete++
      } catch (e) {
        if (!stop.aborted)
          problem.value += n.Name + ' · ' + (e instanceof Error ? e.message : tr('无法测速')) + ' '
      }
    }
  } finally {
    status.value = stop.aborted
      ? tr('已停止')
      : tr('已完成 ') + complete + ' / ' + list.length + tr(' 台')
    running.value = false
    emit('refresh')
  }
}
</script>
<template>
  <div class="speedpanel">
    <fieldset :disabled="running">
      <label v-if="all" class="row"
        >{{ tr('测速节点')
        }}<select v-model="scope">
          <option value="">{{ tr('全部可测节点 · 依次测') }}</option>
          <option v-for="n in available" :key="n.Name">{{ n.Name }}</option>
        </select></label
      >
      <label class="row"
        >{{ tr('当前网络')
        }}<select v-model="network">
          <option v-for="n in ['Wi-Fi', '5G', '4G', tr('有线'), tr('其他')]" :key="n">{{ n }}</option>
        </select></label
      >
      <label class="row"
        >{{ tr('访问路径')
        }}<select v-model="path">
          <option v-for="(v, k) in pathNames" :value="k" :key="k">{{ v }}</option>
        </select></label
      >
      <nav class="tabs three">
        <button v-for="(v, k) in modeNames" :key="k" :class="{ chosen: mode === k }" @click="mode = k">
          {{ v }}
        </button>
      </nav>
    </fieldset>
    <p v-if="!plan.length">{{ tr('没有可测速的在线节点。远端需先配置独立的 HTTPS 测速入口。') }}</p>
    <p v-else>
      {{
        mib
          ? tr('本轮最多传输 ') + mib + tr(' MiB 测试数据，另计网络开销。')
          : tr('仅发送少量请求，不跑带宽。')
      }}{{ tr('测量浏览器到测速入口的实际 HTTP 体验，CDN、隧道和代理会影响结果。') }}
    </p>
    <button v-if="!running" class="primary" :disabled="!plan.length" @click="run">
      {{ armed ? tr('确认使用流量并开始') : tr('开始检测') }}
    </button>
    <button v-else class="primary" @click="cancel">{{ tr('停止检测') }}</button>
    <p role="status">{{ status }}</p>
    <p v-if="problem" class="bad">{{ problem }}</p>
    <div v-for="s in history" :key="s.Node + s.Batch" class="record">
      <div class="row">
        <b>{{ s.Node }}</b
        ><small>{{ stamp(s.At) }}</small>
      </div>
      <p>{{ s.Network }} · {{ pathNames[s.Path] }} · {{ modeNames[s.Mode] }}</p>
      <div class="triplet">
        <div>
          {{ tr('响应 ms') }}<b>{{ val(s.Latency) }}</b>
        </div>
        <div>
          {{ tr('下载 Mbps') }}<b>{{ val(s.Down) }}</b>
        </div>
        <div>
          {{ tr('上传 Mbps') }}<b>{{ val(s.Up) }}</b>
        </div>
      </div>
      <p>
        {{ tr('波动 ') }}{{ val(s.Jitter) }}{{ tr(' ms · 负载响应 ') }}{{ val(s.Loaded)
        }}{{ tr(' ms · 失败 ') }}{{ s.Errors }} / {{ s.Attempts }}
      </p>
    </div>
  </div>
</template>
