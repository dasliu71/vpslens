<script setup lang="ts">
import { tr, language, changeLanguage, eventText } from './language'
import { computed, onUnmounted, ref, watch } from 'vue'
import { t, diagnostic, measureNode } from './measure'
import { demo, api, stamp, pathNames, modeNames, val, median, type Device, type Speed } from './client'
const props = defineProps<{
  nodes: Device[]
  node: string
  compact?: boolean
  all: boolean
  speeds: Speed[]
}>()
const emit = defineEmits<{ refresh: []; more: [] }>()
const available = computed(() => props.nodes.filter((n) => n.Online && n.CanSpeed))
const scope = ref(props.all ? '' : props.node),
  network = ref(t('当前网络', 'Current')),
  path = ref('unknown'),
  mode = ref(props.all ? 'quick' : 'standard')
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
const immediate = ref<Speed>()
const latest = computed(
  () =>
    [immediate.value, ...history.value]
      .filter((x): x is Speed => !!x && x.Mode !== 'quick')
      .sort((a, b) => b.At - a.At)[0],
)
const success = computed(() => history.value.find((s) => !s.Failure && s.Up != null && s.Down != null))
const previousDown = computed(() =>
  history.value.find((s) => s.Down != null && s.Batch !== latest.value?.Batch),
)
const copied = ref(false)
async function copyReport() {
  const s = latest.value
  if (!s?.Failure) return
  try {
    await navigator.clipboard.writeText(
      'VPSLens 6.2.0 · ' + s.Mode + ' · ' + diagnostic(s.Failure) + ' · ' + s.Errors + '/' + s.Attempts,
    )
    copied.value = true
  } catch {
    problem.value = t('复制失败，可手动选择错误提示', 'Copy failed. Select the error manually.')
  }
}
async function run(onlyUpload = false) {
  copied.value = false
  if (running.value || !plan.value.length) return
  if (mib.value && !armed.value && !props.compact) {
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
        const result = await measureNode(
          n.Name,
          mode.value,
          network.value,
          path.value,
          batch,
          stop,
          (v) => (status.value = v),
          onlyUpload,
        )
        immediate.value = result
        try {
          await api('/api/speeds', result)
        } catch {
          throw Error(t('记录保存失败', 'Could not save the result'))
        }
        if (result.Failure) throw Error(diagnostic(result.Failure))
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
  <section v-if="compact" class="local">
    <div class="row">
      <h2>
        <svg
          width="19"
          height="19"
          viewBox="0 0 24 24"
          fill="none"
          stroke="currentColor"
          stroke-width="2"
          stroke-linecap="round"
        >
          <path d="M3.5 18a10 10 0 1 1 17 0M12 14l5-6" />
          <circle cx="12" cy="14" r="1.5" /></svg
        >{{ tr('本地测速') }}
      </h2>
      <button v-if="running" class="start" @click="cancel">{{ tr('停止检测') }}</button>
      <button v-else class="start" :disabled="demo || !plan.length" @click="run()">
        {{ t('开始测速', 'Start test') }} · 5 MiB
      </button>
    </div>
    <div class="triplet">
      <div>
        {{ tr('响应 ms') }}<b>{{ val(latest?.Latency) }}</b>
      </div>
      <div>
        {{ tr('下载 Mbps') }}<b>{{ val(latest?.Down) }}</b>
      </div>
      <div>
        {{ tr('上传 Mbps') }}<b>{{ val(latest?.Up) }}</b>
      </div>
    </div>
    <p v-if="running" role="status">{{ status }}</p>
    <p v-else-if="problem || latest?.Failure" class="bad" role="alert">
      {{ problem || diagnostic(latest!.Failure!) }}
    </p>
    <p v-else-if="!demo && !plan.length">
      {{ tr('没有可测速的在线节点。远端需先配置独立的 HTTPS 测速入口。') }}
    </p>
    <template v-if="!running && latest?.Failure">
      <div class="row">
        <button class="link" @click="copyReport">
          {{ copied ? t('已复制', 'Copied') : t('复制脱敏诊断', 'Copy diagnostics') }}
        </button>
        <button
          v-if="latest.Failure.startsWith('up/')"
          class="link"
          :disabled="!plan.length"
          @click="run(true)"
        >
          {{ t('仅重试上传', 'Retry upload') }} · 512 KiB
        </button>
      </div>
      <p v-if="success">
        {{ t('上次成功', 'Last success') }} {{ stamp(success.At) }} ↓ {{ val(success.Down) }} ↑
        {{ val(success.Up) }} Mbps
      </p>
    </template>
    <p v-if="!running && latest?.Up != null && latest.Down == null && previousDown">
      {{ t('上次下载', 'Last download') }} · {{ stamp(previousDown.At) }} ·
      {{ val(previousDown.Down) }} Mbps
    </p>
    <div class="row statusline">
      <small
        >{{
          node === nodes[0]?.Name
            ? t('当前面板入口', 'Current path')
            : t('远端测速入口', 'Remote endpoint')
        }}{{ latest ? ' · ' + stamp(latest.At) : ''
        }}<template v-if="latest?.Jitter != null"> · ±{{ val(latest.Jitter) }} ms</template></small
      >
      <button v-if="!demo" class="link" @click="emit('more')">{{ t('详情', 'Details') }} ›</button>
    </div>
  </section>
  <div v-else class="speedpanel">
    <p v-if="demo">
      {{
        t(
          '同一批次的三台模拟结果。请在自托管面板发起真实测速，代理和 CDN 会影响读数。',
          'Simulated results from one batch. Run a real test on your own dashboard. Proxies and CDNs affect results.',
        )
      }}
    </p>
    <template v-else>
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
            <option
              v-for="n in [t('当前网络', 'Current'), 'Wi-Fi', '5G', '4G', tr('有线'), tr('其他')]"
              :key="n"
            >
              {{ n }}
            </option>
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
      <button v-if="!running" class="primary" :disabled="!plan.length" @click="run()">
        {{ armed ? tr('确认使用流量并开始') : tr('开始检测') }}
      </button>
      <button v-else class="primary" @click="cancel">{{ tr('停止检测') }}</button>
      <p role="status">{{ status }}</p>
      <p v-if="problem" class="bad">{{ problem }}</p>
    </template>
    <div v-for="s in history" :key="s.Node + s.Batch" class="record">
      <div class="row">
        <b>{{ s.Node }}</b><small>{{ stamp(s.At) }}</small>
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
      <p v-if="s.Failure" class="bad">{{ diagnostic(s.Failure) }}</p>
      <p>
        {{ tr('波动 ') }}{{ val(s.Jitter) }}{{ tr(' ms · 负载响应 ') }}{{ val(s.Loaded)
        }}{{ tr(' ms · 失败 ') }}{{ s.Errors }} / {{ s.Attempts }}
      </p>
    </div>
  </div>
</template>
