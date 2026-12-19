<script setup lang="ts">
import { tr, language, changeLanguage, eventText } from './language'
import { computed } from 'vue'
const props = defineProps<{ values?: (number | null)[]; failures?: number[]; metric?: boolean }>()
const view = computed(() => {
  const data = props.values ?? []
  const valid = data.filter((x): x is number => x != null)
  const lo = Math.min(...valid),
    hi = Math.max(...valid)
  const span = Math.max(hi - lo, props.metric ? 6 : Math.max(0.1, hi * 0.08))
  let path = '',
    bad = '',
    join = false
  for (let i = 0; i < data.length; i++) {
    const x = 1 + (98 * i) / (data.length - 1),
      v = data[i]
    if (props.failures?.[i]) bad += 'M' + x.toFixed(1) + ' 24v-3 '
    if (v == null) {
      join = false
      continue
    }
    const y = 12 - (17 * (v - (hi + lo) / 2)) / span
    path += (join ? 'L' : 'M') + x.toFixed(1) + ' ' + y.toFixed(1) + (join ? ' ' : 'h.05 ')
    join = true
  }
  return { path, bad }
})
</script>
<template>
  <svg
    v-if="view.path || view.bad"
    class="spark"
    viewBox="0 0 100 26"
    preserveAspectRatio="none"
    role="img"
    :aria-label="tr('近 24 小时趋势')"
  >
    <path
      :d="view.path"
      fill="none"
      stroke="currentColor"
      vector-effect="non-scaling-stroke"
      stroke-width="1.5"
      stroke-linecap="round"
      stroke-linejoin="round"
    />
    <path :d="view.bad" fill="none" stroke="#ed802a" stroke-width="1.7" stroke-linecap="round" />
  </svg>
  <span v-else-if="!metric" class="muted">{{ tr('暂无数据') }}</span>
</template>
