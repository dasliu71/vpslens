<script setup lang="ts">
import {computed,onMounted,ref} from 'vue'
import {api,stamp,val,demo} from './client'
import {t} from './measure'
type Summary={planned:number;observed:number;success:number;failed:number;missing:number;p50:number|null;p95:number|null;tls_p50?:number;tls_p95?:number}
type Hop={ttl:number;asn:number|null;ms:number|null;loss:number|null}
type Row={label:string;region:string;carrier:string;family:number;kind:string;generation:string;summary:Summary;daily?:(Summary&{at:number})[];history:{at:number;status:string;ms?:number;reached?:boolean;hops?:Hop[];clues?:string[]}[]}
type Snapshot={host?:{at:number;steal:number|null;load:number|null}[];at:number;series:Row[];routes:Row[];external:{at:number;family:number;kind:string;label:string;status:string;summary:string;paths?:{path:number[];count:number}[];observed_paths?:number;common_paths?:number;changed_paths?:number;dataset_timestamp?:string;hops?:Hop[];credit?:string;feed_timestamp?:string|number}[]}
const data=ref<Snapshot>(),error=ref(false),busy=ref(false),family=ref(0),tab=ref('latency'),region=ref('')
const tabs=[['latency',t('持续监测','Continuous')],['routes',t('回程证据','Return routes')],['external',t('去程 / BGP / IP','Forward / BGP / IP')],['host',t('宿主机','Host')]]
const regions=computed(()=>[...new Set((data.value?.series||[]).concat(data.value?.routes||[]).map(r=>r.region))].sort())
const selected=computed(()=>(tab.value==='routes'?data.value?.routes:data.value?.series)?.filter(r=>(!family.value||r.family===family.value)&&(!region.value||r.region===region.value))||[])
const stale=computed(()=>data.value&&Date.now()/1000-data.value.at>1800)
async function refresh(){busy.value=true;error.value=false;try{data.value=await api<Snapshot>('/api/quality-snapshot')}catch{data.value=undefined;error.value=true}finally{busy.value=false}}
onMounted(refresh)
</script>
<template>
<section class="card quality-workbench">
  <div class="row"><h2>{{t('网络质量 · 证据工作台','Network quality · evidence')}}</h2><button class="link" :disabled="busy" @click="refresh">{{t('刷新','Refresh')}}</button></div>
  <p v-if="busy">{{t('读取中…','Loading…')}}</p>
  <p v-else-if="error">{{t('尚未配置或采集器不可用；不会使用其他节点的数据代替。','Collector not configured or unavailable. No substitute node data.')}}</p>
  <template v-else-if="data">
  <p v-if="demo"><b>{{t('演示数据 · 非真实服务器','Demo data · not real measurements')}}</b></p><p>{{t('本机采集 · 最后快照','Local collector · last snapshot')}} {{stamp(data.at)}} <b v-if="stale">{{t('数据可能过期','Possibly stale')}}</b></p>
  <div class="qcontrols"><button v-for="[id,name] in tabs" :key="id" :aria-pressed="tab===id" @click="tab=id">{{name}}</button></div>
  <div class="qcontrols"><select v-model.number="family"><option :value="0">{{t('全部地址族','All families')}}</option><option :value="4">IPv4</option><option :value="6">IPv6</option></select><select v-model="region"><option value="">{{t('全部地区','All regions')}}</option><option v-for="r in regions" :key="r">{{r}}</option></select></div>
  <template v-if="tab==='latency'">
  <p>{{t('最近24小时；成功、失败与缺采独立计数，P50/P95仅统计成功TCP连接。不同目标代际不合并。','Last 24 hours. Success, failure and missing are separate; percentiles use successful TCP connections only. Target generations are never merged.')}}</p>
  <article v-for="r in selected" :key="r.generation" class="qrecord"><b>{{r.region}} · {{r.carrier}} · IPv{{r.family}} · {{r.label}}</b><div class="qgrid"><span>P50 <strong>{{val(r.summary.p50)}} ms</strong></span><span>P95 <strong>{{val(r.summary.p95)}} ms</strong></span><span>{{t('覆盖','Coverage')}} <strong>{{r.summary.observed}}/{{r.summary.planned}}</strong></span></div><p v-if="r.kind==='tls'">TLS P50 {{val(r.summary.tls_p50)}} ms · P95 {{val(r.summary.tls_p95)}} ms</p><small>{{t('成功/失败/缺采','Success/failure/missing')}} {{r.summary.success}} / {{r.summary.failed}} / {{r.summary.missing}}</small><details><summary>{{t('近期48个样本','Last 48 samples')}}</summary><p v-for="s in r.history.slice(-48).reverse()" :key="s.at">{{stamp(s.at)}} · {{s.status}} · {{val(s.ms)}} ms</p></details><details v-if="r.daily?.length"><summary>{{t('按UTC日历史统计','UTC-day history')}}</summary><p v-for="d in r.daily" :key="d.at">{{new Date(d.at*1000).toISOString().slice(0,10)}} · P50 {{val(d.p50)}} ms · P95 {{val(d.p95)}} ms · {{d.observed}}/{{d.planned}}</p></details></article>
  </template>
  <template v-else-if="tab==='routes'"><p>{{t('服务器至目标的TCP MTR；终点未证实不代表线路中断。逐跳丢包不等于终点丢包。','Server-to-target TCP MTR. An unconfirmed endpoint does not prove failure. Hop loss is not terminal loss.')}}</p><article v-for="r in selected" :key="r.generation" class="qrecord"><b>{{r.region}} · {{r.carrier}} · IPv{{r.family}}</b><p v-if="!r.history.length">{{t('未采集','Not sampled')}}</p><details v-for="s in r.history.slice().reverse()" :key="s.at"><summary>{{stamp(s.at)}} · {{s.reached?t('终点已确认','Endpoint confirmed'):t('终点未确认','Endpoint unconfirmed')}}</summary><p v-if="s.clues?.length">{{t('观察到的线路线索（非商业等级认证）','Observed network clues (not tier certification)')}}: {{s.clues.join(' · ')}}</p><p v-for="h in s.hops" :key="h.ttl">{{h.ttl}} · {{h.asn?'AS'+h.asn:'—'}} · {{val(h.ms)}} ms · {{val(h.loss)}}%</p></details></article></template>
  <template v-else-if="tab==='host'"><p>{{t('CPU steal 是虚拟机等待宿主机CPU的时间比例，不等于网络丢包。','CPU steal is hypervisor CPU wait, not network loss.')}}</p><article v-for="h in data.host?.slice(-48).reverse()" :key="h.at" class="qrecord">{{stamp(h.at)}} · Steal {{val(h.steal)}}% · Load {{val(h.load)}}</article><p v-if="!data.host?.length">{{t('未采集','Not sampled')}}</p></template><template v-else><p>{{t('外部服务须单独启用及验证。空白不代表通过。','External services require separate enablement and validation. Empty does not mean passed.')}}</p><article v-for="e in data.external.filter(x=>!family||x.family===family)" :key="e.at+e.label+e.kind" class="qrecord"><b>{{e.label}} · {{e.kind}} · IPv{{e.family}}</b><p>{{stamp(e.at)}} · {{e.status}} · {{e.summary}}</p><small v-if="e.credit">{{e.credit}} · {{e.feed_timestamp}}</small><details v-if="e.paths?.length"><summary>{{t('BGP观察路径','Observed BGP paths')}} {{e.observed_paths}} · {{e.dataset_timestamp}}</summary><p v-if="e.common_paths!=null">{{t('同期共同观察点的变化','Changed paths among common peers')}} {{e.changed_paths}}/{{e.common_paths}}</p><p v-for="p in e.paths" :key="p.path.join('-')">{{p.path.map(a=>'AS'+a).join(' → ')}} × {{p.count}}</p></details><details v-if="e.hops?.length"><summary>{{t('逐跳延迟','Hop latency')}}</summary><p v-for="h in e.hops" :key="h.ttl">{{h.ttl}} · {{val(h.ms)}} ms</p></details></article></template>
  <p v-if="(tab==='latency'||tab==='routes')&&!selected.length">{{t('所选范围尚无数据','No data for selection')}}</p>
  </template>
</section>
</template>
<style scoped>
.quality-workbench{min-width:0}.qcontrols{display:flex;flex-wrap:wrap;gap:8px;margin:8px 0}.qcontrols button,.qcontrols select{min-height:44px;max-width:100%}.qcontrols button[aria-pressed=true]{font-weight:700;text-decoration:underline}.qrecord{padding:12px 0;border-top:1px solid var(--border,#ddd);overflow-wrap:anywhere}.qgrid{display:grid;grid-template-columns:repeat(3,minmax(0,1fr));gap:4px;margin:8px 0}.qgrid strong{display:block}.qrecord summary{min-height:44px;padding-top:8px;cursor:pointer}
</style>
