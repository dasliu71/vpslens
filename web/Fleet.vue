<script setup lang="ts">
import { isBackup, size, orderNet, latency, estimate } from "./fleet-ui"
import { tr, language } from './language'
import { ref, computed, onUnmounted, watch } from 'vue'
import { api, val, type Device, type Route } from './client'
const props = defineProps<{ nodes: Device[] }>()
const emit = defineEmits<{ choose: [name: string]; health: [name:string] }>()
const text = ref(''),
  order = ref('name'),
  group = ref('')
const tags = computed(() => Array.from(new Set(props.nodes.map((n) => n.Region).filter(Boolean))))
const filtered = computed(() =>
  props.nodes
    .filter(
      (n) =>
        (!group.value || n.Region === group.value) &&
        (n.Name + ' ' + n.Region).toLowerCase().includes(text.value.trim().toLowerCase()),
    )
    .sort((a, b) =>
      order.value === 'cpu'
        ? (b.Live?.cpu ?? -1) - (a.Live?.cpu ?? -1)
        : order.value === 'status'
          ? Number(a.Online) - Number(b.Online)
          : a.Name.localeCompare(b.Name, 'zh-CN'),
    ),
)
type Info = { pct:number|null; limit: string; expiry: string; routes: Route[] }
const extras = ref<Record<string, Info>>({})
async function refresh() {
  for (const n of props.nodes) {
    try {
      const [a, r] = await Promise.all([
        api<{ Usage: { Limit: number; Used: number | null; ExpiryDays: number | null } }>(
          '/api/overview?node=' + encodeURIComponent(n.Name),
        ),
        api<Route[]>('/api/routes?node=' + encodeURIComponent(n.Name)).catch(() => [] as Route[]),
      ])
      const u = a.Usage
      const cap=u.Limit
      extras.value[n.Name] = {
        pct:cap && u.Used!=null ? Math.min(100,u.Used/cap*100) : null,
        limit:size(u.Used)+(cap?' / '+size(cap):''),
        expiry:
          u.ExpiryDays == null
            ? ''
            : u.ExpiryDays < 0
              ? tr('已到期')
              : tr('剩余 ') + u.ExpiryDays + tr(' 天'),
        routes: r || [],
      }
    } catch {}
  }
}
watch(() => props.nodes.map((n) => n.Name).join('|'), refresh, { immediate: true })
const timer = window.setInterval(() => {
  if (!document.hidden) void refresh()
}, 60000)
onUnmounted(() => clearInterval(timer))
const zh = language === 'zh'
const resources = {cpu:'CPU', mem:tr('内存'), disk:tr('存储')}
function speed(v?:number|null) {
  if (v == null) return '—'
  const i = Math.min(3, Math.floor(Math.log2(Math.max(1,v))/10))
  return val(v/1024**i, i ? 1 : 0)+' '+['B','KiB','MiB','GiB'][i]+'/s'
}
const rank = (s:string) => /电信/.test(s)?0:/联通/.test(s)?1:/移动/.test(s)?2:3
function probes(n:Device) {
  return Object.entries(n.Probes || {}).map(([k,v])=>{
    const label=k.slice(k.indexOf('/')+1)
    const r=extras.value[n.Name]?.routes?.find(x=>x.Label===label)
    const line=r?.Quality?.Line
    const suffix = Object.keys(n.Probes || {}).some(key=>key!==k && key.endsWith("/"+label)) ? " "+k.split("/")[0].toUpperCase() : ""
    return {k,label:label+suffix,v,line:estimate(r)}
  }).sort((a,b)=>rank(a.label)-rank(b.label)||a.k.localeCompare(b.k))
}
function countryFlag(country?:string) {
  const code=(country||'').toUpperCase()
  return /^[A-Z]{2}$/.test(code) ? Array.from(code,c=>String.fromCodePoint(127397+c.charCodeAt(0))).join('') : ''
}
function fresh(n:Device){return n.Online && !!n.Checked && n.At-n.Checked<=90}
</script>
<template>
  <div class="row fleethead">
    <h2>{{ tr('我的服务器') }}</h2>
    <small>{{ nodes.filter((n) => n.Online).length }} / {{ nodes.length }}{{ tr(' 在线') }}</small>
  </div>
  <div class="filters" v-if="nodes.length >= 6">
    <input
      v-model="text"
      type="search"
      :placeholder="tr('搜索名称或地区')"
      :aria-label="tr('搜索服务器')"
    />
    <select v-model="group" :aria-label="tr('地区')">
      <option value="">{{ tr('全部地区') }}</option>
      <option v-for="g in tags" :key="g">{{ g }}</option>
    </select>
    <select v-model="order" :aria-label="tr('排序')">
      <option value="name">{{ tr('按名称') }}</option>
      <option value="cpu">{{ tr('按 CPU') }}</option>
      <option value="status">{{ tr('离线优先') }}</option>
    </select>
  </div>
  <div class="fleetgrid servers" :class="{'three-nodes':filtered.length===3}">
    <section v-for="n in filtered" :key="n.Name" class="server">
      <button class="wide node" @click="emit('choose', n.Name)">
        <span class="identity">
          <strong><span v-if="countryFlag(n.Country)">{{countryFlag(n.Country)}} </span>{{ n.Name }}</strong>
          <span v-if="n.Role" class="role" :class="{backup:isBackup(n)}">{{n.Role}}</span>
          <span class="state" :class="{down:!n.Online}">{{ n.Online ? (zh?'在线':'Online') : (zh?'离线':'Offline') }}</span>
          <span aria-hidden="true" class="arrow">›</span>
        </span>
        <span class="caption">{{[n.Region,n.Price,n.Bandwidth,extras[n.Name]?.expiry].filter(Boolean).join(' · ')}}</span>
        <span class="allowance"><span>{{zh?'本月流量':'Monthly traffic'}}<small v-if="n.Usage?.Gap"> · {{zh?'采集有缺口':'Data gap'}}</small></span><b>{{extras[n.Name]?.limit || '—'}}</b></span>
        <span v-if="extras[n.Name]?.pct!=null" class="track quota"><span :style="{width:extras[n.Name].pct+'%'}"></span></span>
        <span class="resources">
          <span v-for="(label,k) in resources" :key="k">
            <span class="reading">{{ label }} <b>{{ n.Online && n.Live?.[k]!=null ? val(n.Live[k],k==='cpu'?0:1)+'%' : '—' }}</b></span>
            <span class="track"><span :style="{width:(n.Online ? Math.min(100, Math.max(0,n.Live?.[k]??0)) : 0)+'%'}"></span></span>
          </span>
        </span>
        <span class="speeds">
          <span><b>↑</b> {{ tr('上传') }} <strong>{{ n.Online ? speed(n.Live?.tx) : '—' }}</strong></span>
          <span><b>↓</b> {{ tr('下载') }} <strong>{{ n.Online ? speed(n.Live?.rx) : '—' }}</strong></span>
        </span>
        <template v-if="nodes.length<6">
          <span class="net labels"><span>{{zh?'检测目标':'Target'}}</span><span>{{zh?'回程初判':'Est. route'}}</span><span>{{zh?'延迟':'Latency'}}</span></span>
          <span v-if="!fresh(n)" class="caption">{{tr('数据过期')}}</span>
          <span v-else-if="!probes(n).length" class="caption">{{zh?'暂无检测数据':'No probe data'}}</span>
          <template v-else>
            <span class="net entry" v-for="p in probes(n)" :key="p.k">
              <span>{{ p.label }}</span><span>{{ p.line }}</span>
              <strong :class="[latency(p.v),{bad:p.v==null}]" >{{ p.v==null ? tr('失败') : val(p.v)+' ms' }}</strong>
            </span>
          </template>
        </template>

      </button>
      <div class="node-actions">
        <button @click="emit('health',n.Name)" :aria-label="n.Name+' · '+(zh?'网络体检':'Network health')">
          <svg width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" aria-hidden="true"><path d="M1 12h5l3-9 5 18 3-9h6"/></svg>
          {{zh?'网络体检':'Network health'}}
        </button>
        <button @click="emit('choose',n.Name)">{{zh?'查看详情':'View details'}} ›</button>
      </div>
    </section>
  </div>
  <p v-if="!filtered.length">{{ tr('没有匹配的节点') }}</p>
</template>
<style scoped>
.servers{align-items:stretch}
.allowance{display:flex;justify-content:space-between;gap:6px;align-items:center;margin-top:11px;font-size:12px;color:var(--muted)}
.allowance b{color:var(--fg);font-weight:600}
.allowance small{color:var(--amber);font-size:10px}
.role{color:var(--fast);background:color-mix(in srgb,currentColor 9%,transparent);font-size:11px;padding:2px 6px;border-radius:6px;white-space:nowrap}
.role.backup{color:var(--accent)}
.server{min-width:0;padding:0;box-shadow:0 3px 14px #10295308;border:1px solid var(--line);border-radius:19px}
.server{display:flex;flex-direction:column}
.node-actions{margin:auto 16px 10px;display:grid;grid-template-columns:1fr 1fr;gap:8px;padding-top:8px;border-top:1px solid var(--line)}
.node-actions button{display:flex;align-items:center;justify-content:center;gap:4px;min-height:44px;padding:4px 6px;border:1px solid var(--line);border-radius:10px;font-size:13px;color:var(--accent);font-weight:550;white-space:normal}
.server .node{display:flex;flex-direction:column;align-items:stretch;padding:20px 20px 10px;border-radius:inherit;overflow-wrap:anywhere}
.node:focus-visible{outline:3px solid var(--accent)}
@media(hover:hover){.server:hover{border-color:var(--accent)}}
.identity,.reading,.speeds>span{display:flex;align-items:center;gap:6px}
.identity strong{font-size:19px;letter-spacing:-.35px;margin-right:auto}
.state{display:flex;gap:6px;align-items:center;font-size:12px;white-space:nowrap}
.state:before{content:'';width:7px;height:7px;background:#13b981;border-radius:50%}
.down:before{background:#ef5555}
.arrow{color:var(--muted);font-size:21px;margin-left:4px}
.caption,.reading,.speeds,.labels{font-size:12px;color:var(--muted)}
.caption{margin-top:5px;line-height:1.5}
.resources,.speeds,.net{display:grid;grid-template-columns:repeat(3,minmax(0,1fr));gap:18px}
.resources{margin:20px 0 16px}
.reading{justify-content:space-between}
.reading b,.speeds strong{color:var(--fg);font-size:14px;font-weight:600}
.track,.track span{display:block;height:5px;border-radius:4px;background:var(--track);margin-top:7px}
.track span{background:var(--accent);margin:0}
.resources>span:nth-child(2) .track span{background:#8866ed}
.resources>span:last-child .track span{background:#18ad9c}
.speeds{grid-template-columns:1fr 1fr;border-block:1px solid var(--line);padding:13px 0}
.speeds b{color:var(--accent);font-size:16px}
.speeds>span+span b{color:#15a993}
.speeds strong{margin-left:auto}
.net{grid-template-columns:1fr 1fr 1fr;gap:5px;align-items:center}
.net>:last-child{text-align:right}
.net>:nth-child(2){text-align:center}
.labels{padding:14px 0 6px}
.entry{min-height:32px;font-size:14px}
.entry span+span{color:var(--muted);font-size:13px}
.entry strong{font-size:14px;font-weight:600;letter-spacing:0}
.open{margin-top:auto;padding-top:12px;color:var(--accent);font-size:12px;text-align:right}
@media(max-width:540px){
.server .node{padding:12px 15px 5px}
.identity strong{font-size:16px}.allowance{margin-top:7px}.caption{font-size:11px}.resources{margin:11px 0}
.resources{gap:13px}
.speeds{gap:14px;padding:8px 0}
.speeds>span{gap:3px}
.speeds strong,.reading b,.entry{font-size:13px}
.labels{padding:10px 0 4px}
.entry{min-height:25px}
.node-actions button{min-height:44px}
}
@media(max-width:365px){.server .node{padding:12px 12px 5px}.speeds{gap:8px}.speeds strong{font-size:11px}.resources{gap:9px}}
@media(min-width:1160px){.servers.three-nodes{grid-template-columns:repeat(3,minmax(0,1fr))}.servers.three-nodes .server .node{padding:15px 13px 8px}.servers.three-nodes .identity{flex-wrap:wrap;gap:5px}.servers.three-nodes .identity strong{font-size:17px}.servers.three-nodes .resources{gap:9px}}
@media(max-width:365px){.node-actions{margin-inline:12px}.identity{flex-wrap:wrap}.identity strong{min-width:0}}
</style>
