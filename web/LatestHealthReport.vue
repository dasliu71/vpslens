<script setup lang="ts">
import { computed } from 'vue'
import { language } from './language'
import type { Quality } from './client'
type Latency = { Province:string; Carrier:string; Stats:{ Median?:number|null; Valid:number; Attempts:number } }
type Route = { Province:string; Carrier:string; Protocol:string; Status:string; Reached:boolean; Visible:number; At?:number; Quality?:Quality; ConflictingEvidence?:boolean }
const props=defineProps<{ evidence?:{Latency?:Latency; Route?:Route}[]; node:string; time:string; state:string; pane?:string; canCompare:boolean; canShare:boolean }>()
const emit=defineEmits<{pane:[string]; close:[]}>()
const regions=[['BJ','北京','Beijing'],['SH','上海','Shanghai'],['JX','江西','Jiangxi'],['GD','广东','Guangdong']]
const carriers=[['telecom','电信','Telecom'],['unicom','联通','Unicom'],['mobile','移动','Mobile']]
const protocols=['tcp','udp']
const t=(zh:string,en:string)=>language==='en'?en:zh
const text=(row:string[])=>t(row[1]!,row[2]!)
const key=(p:string,c:string,proto?:string)=>p+'/'+c+(proto?'/'+proto:'')
const model=computed(()=>{
  const latency=new Map<string,Latency>()
  const routes=new Map<string,Route>()
  const inScope=(e:Latency|Route)=>regions.some(([p])=>p===e.Province)&&carriers.some(([c])=>c===e.Carrier)
  for(const row of props.evidence??[]){
    if(row.Latency&&inScope(row.Latency)) latency.set(key(row.Latency.Province,row.Latency.Carrier),row.Latency)
    if(row.Route&&inScope(row.Route)&&protocols.includes(row.Route.Protocol)) routes.set(key(row.Route.Province,row.Route.Carrier,row.Route.Protocol),row.Route)
  }
  let valid=0, attempts=0
  for(const {Stats:s} of latency.values()){valid+=s.Valid;attempts+=s.Attempts}
  const counts=protocols.map(proto=>{
    const rows=[...routes.values()].filter(r=>r.Protocol===proto && (['reached','endpoint-only','unconfirmed','missing-evidence','tool-failed','tool-timeout'].includes(r.Status) || r.Status==='cancelled'&&!!r.At))
    return { proto, total:rows.length, reached:rows.filter(r=>r.Reached&&(r.Status==='reached'||r.Status==='endpoint-only')).length }
  })
  return {latency,routes,valid,attempts,counts}
})
function latency(p:string,c:string){
  const s=model.value.latency.get(key(p,c))?.Stats
  return s&&s.Valid>0&&s.Median!=null&&Number.isFinite(s.Median)?s.Median.toFixed(1):'—'
}
function inferred(r?:Route){
  if(!r||!r.Visible||r.ConflictingEvidence||!['reached','unconfirmed'].includes(r.Status)) return ''
  const label=r.Quality?.Raw||r.Quality?.Line
  if(!label||label==='NoData') return ''
  return label.replace(/^CN2(GIA|GT)$/,'CN2 $1')
}
function line(p:string,c:string){
  const tcp=inferred(model.value.routes.get(key(p,c,'tcp')))
  const udp=inferred(model.value.routes.get(key(p,c,'udp')))
  if(tcp&&tcp===udp) return [tcp]
  const labels=[tcp&&('TCP '+tcp),udp&&('UDP '+udp)].filter(Boolean)
  return labels.length?labels:[t('未确认','Unconfirmed')]
}
</script>

<template>
  <header class="latest-report-header">
    <div class="latest-report-title">
      <h3 id="health-latest-title" tabindex="-1">{{ t('网络体检','Network check') }}</h3>
      <button class="latest-report-close" type="button" @click="emit('close')">{{ t('关闭','Close') }}</button>
    </div>
    <div class="latest-report-meta">
      <span v-if="node" class="latest-report-node">{{ node }}</span><time>{{ time }}</time><span v-if="state" class="latest-report-state">{{ state }}</span>
    </div>
    <div class="latest-report-meta">
      <span>{{ t('延迟（ms）与回程推断','Latency (ms) and inferred routes') }}</span>
      <b class="latest-report-count">{{ t('延迟采样','Latency samples') }} {{ model.valid }}/{{ model.attempts }}</b>
    </div>
  </header>
  <table class="latest-report-table" :aria-label="t('四地延迟与回程推断','Four-region latency and inferred routes')">
    <colgroup><col class="latest-report-region"><col><col><col></colgroup>
    <thead><tr><th scope="col">{{ t('地区','Region') }}</th><th v-for="c in carriers" :key="c[0]" scope="col">{{ text(c) }}</th></tr></thead>
    <tbody><tr v-for="p in regions" :key="p[0]"><th scope="row">{{ text(p) }}</th><td v-for="c in carriers" :key="c[0]">
      <strong class="latest-report-ms">{{ latency(p[0]!,c[0]!) }}</strong>
      <small v-for="label in line(p[0]!,c[0]!)" :key="label" class="latest-report-line">{{ label }}</small>
    </td></tr></tbody>
  </table>
  <div class="latest-report-totals">
    <span v-for="c in model.counts" :key="c.proto">{{ c.proto.toUpperCase() }} {{ t('终点确认','endpoints confirmed') }} {{ c.reached }}/{{ c.total }}</span>
  </div>
  <nav class="latest-report-nav" :aria-label="t('报告操作','Report actions')">
    <button type="button" :aria-expanded="pane==='detail'" @click="emit('pane','detail')">{{ t('检测详情','Details') }}</button>
    <button type="button" :disabled="!canCompare" :aria-expanded="pane==='compare'" @click="emit('pane','compare')">{{ t('历史对比','Compare history') }}</button>
    <button type="button" :disabled="!canShare" :aria-expanded="pane==='share'" @click="emit('pane','share')">{{ t('分享报告','Share report') }}</button>
  </nav>
</template>

<style scoped>
.latest-report-header{display:grid;gap:6px;align-items:stretch;justify-content:stretch;margin:0;padding:0}
.latest-report-title,.latest-report-meta{display:flex;align-items:center;justify-content:space-between;flex-wrap:wrap;gap:4px 10px}
.latest-report-title h3{margin:0;font-size:clamp(20px,4vw,28px);color:var(--fg)}
.latest-report-meta,.latest-report-totals{font-size:clamp(11px,2.6vw,14px);color:var(--muted);min-width:0}
.latest-report-node{margin-inline-end:auto;color:var(--fg);overflow-wrap:anywhere}
.latest-report-state,.latest-report-count{font-weight:600}
.latest-report-count{margin-inline-start:auto;color:light-dark(#08775b,#73dfba)}
.latest-report-close,.latest-report-nav button{min-height:44px;min-width:44px;color:var(--accent);font-weight:650}
.latest-report-table{width:100%;table-layout:fixed;border-collapse:collapse;margin-top:14px;color:var(--fg);font-variant-numeric:tabular-nums}
.latest-report-region{width:21%}
.latest-report-table th,.latest-report-table td{border-bottom:1px solid var(--line);padding:10px 3px;text-align:center;overflow-wrap:anywhere}
.latest-report-table thead th{background:var(--bg);font-size:clamp(11px,2.7vw,15px)}
.latest-report-table th:first-child{text-align:start;padding-inline-start:6px}
.latest-report-table tbody th{font-size:clamp(12px,3vw,17px)}
.latest-report-ms{display:block;font-size:clamp(16px,4.2vw,25px);line-height:1.2}
.latest-report-line{display:block;font-size:clamp(10px,2.6vw,14px);color:var(--muted);line-height:1.35;margin-top:4px}
.latest-report-totals{display:flex;flex-wrap:wrap;column-gap:14px;row-gap:4px;padding:10px 0 12px;border-bottom:1px solid var(--line)}
.latest-report-nav{display:grid;grid-template-columns:repeat(3,minmax(0,1fr));gap:6px;background:none;padding-top:4px}
.latest-report-nav button{background:none;border:0;border-radius:8px;padding:6px 2px;font-size:clamp(11px,3vw,15px);overflow-wrap:anywhere}
.latest-report-nav button[aria-expanded=true],.latest-report-nav button:active{background:var(--bg)}
.latest-report-nav button:focus-visible,.latest-report-close:focus-visible{outline:2px solid var(--accent);outline-offset:2px}
.latest-report-nav button:disabled{opacity:.45}
</style>
