<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref, watch } from 'vue'
import { api, demo, stamp } from './client'
import { language } from './language'
const props = defineProps<{ node: string; nodes: string[] }>()
const emit = defineEmits<{ back: [] }>()
type Sample = { MS: number | null; Failure: string }
type Result = { Planned?:number; ID: string; Province: string; Carrier: string; Protocol: string; Family: string; Attempts: Sample[]; Median: number | null; Status: string; Finished?:boolean; ValidSamples?:number }
type Network = { MTU?:number; Congestion: string; DefaultQueue: string; TCPReceive: string; TCPSend: string }
type Path = { CacheError?:boolean; Observations?:Path["Trace"][]; ID: string; Mode:string; Source?:string; Status:string; Tier:string; Trace?: { Quality?:import("./client").Quality; Hops?:{TTL:number;Address:string;AS:number;MS:number|null}[]; At?:number; Reached:boolean; Visible:number; Alternate:string; Segment:string; Tail:string; Attempts?: {Method:string; Status:string; Visible:number}[]; LegacyEvidence?:{Source:string;Revision:string}; Reinterpretation?:{InterpretedAt:number; Details:{Entrance:string;Source:string;Revision:string;Conflict:boolean}}; Details?: {International:string; Entrance:string; Access:string; LastVisible?:string; Source:string; Revision?:string; Conflict:boolean} } }
type ExternalResult={Holder?:string;Neighbours?:number;Kind:string;ID:string;Region:string;Status:string;Family?:string;Protocol?:string;MeasuredAt?:number;Mapping?:string;BGP?:{Prefix:string;Origin:number};Speed?:{DownloadBytes:number;UploadBytes:number;DownloadMS:number;UploadMS:number}}
type Run = { Stats?:{Done:number; Failed:number; Configured:number; Unexecuted?:number; Budget?:number; Unconfirmed?:number}; SelectedIDs?:string[]; Coverage?:{Province:string; Carrier:string}[]; Batch?:string; TargetSet?:string; Paths?:Path[]; External?:ExternalResult[]; ID: string; Mode: string; Family: string; Protocol: string; State: string; Configured: number; CatalogVersion?: string; Started: number; Ended: number; Results: Result[]; Network: Network }
type Target = { ID: string; Alias: string; Province: string; Carrier: string; Protocol: string; Family: string }
type Catalog = { PublicServices?:boolean; Directory?:boolean; ReturnTargets?: {ID:string; Family:string}[]; Remote?:boolean; Ready?:boolean; Queries?:boolean; Bandwidth?:{ID:string;Region:string}[]; Regions: string[]; Carriers: string[]; Targets: Target[] | null }
const t = (zh: string, en: string) => language === 'en' ? en : zh
const runs = ref<Run[]>([]), selected = ref(''), previous = ref(''), mode = ref('common'), protocol = ref('tcp'), family = ref('IPv4'), ids = ref<string[]>([]), detailID = ref(''), waiting = ref(false), error = ref(''), catalog = ref<Catalog>(), preview = ref('')
const failedBatch=ref<{node:string; payload:Record<string,unknown>; reason:string}[]>([])
const peer=ref(''),peerRuns=ref<Run[]>([]),batchNodes=ref<string[]>([])
function preset(full:boolean){
 mode.value='national';protocol.value='tcp';batchNodes.value=[];consent.value=false;acceptBandwidth.value=false
 routes.value=catalog.value?.Directory?'matrix':'retest'
 queries.value=false
 bandwidth.value=full?(catalog.value?.Bandwidth||[]).slice(0,3).map(x=>x.ID):[]
}
const area=ref("JX"),consent=ref(false)
const directory=computed(()=>!!catalog.value?.Directory&&mode.value==="national"&&protocol.value==="tcp"&&!catalog.value?.Remote)
const routes = ref('reference'), routeIDs=ref<string[]>([]), queries=ref(false), bandwidth=ref<string[]>([]), acceptBandwidth=ref(false)
const endpoint = computed(() => '/api/health?node=' + encodeURIComponent(props.node))
const report = computed(() => runs.value.find(r => r.ID === selected.value) || runs.value[0])
const details=computed(()=>report.value?.Results.find(x=>x.ID===detailID.value))
type ReportKey = {node:string;id:string}
const deleteKey=ref<ReportKey>(), previewKey=ref<ReportKey>()
const matches=(key?:ReportKey)=>!!key&&key.node===props.node&&key.id===report.value?.ID
const running = computed(() => runs.value.find(r => r.State === 'running'))
const targets = computed(() => (catalog.value?.Targets || []).filter(x => x.Protocol === protocol.value && x.Family === family.value))
const comparing = computed(() => (peer.value?peerRuns.value:runs.value).find(r=>r.ID===previous.value))
const comparable = computed(()=>{const a=report.value,b=comparing.value;return !!(a?.TargetSet && b?.TargetSet && a.TargetSet===b.TargetSet && b.Family===a.Family && b.Protocol===a.Protocol && (!peer.value || !!a.Batch && a.Batch===b.Batch && Math.abs(a.Started-b.Started)<=300))})
const lookup = computed(() => new Map(report.value?.Results.filter(r=>r.Province&&r.Carrier).map(r=>[r.Province+'/'+r.Carrier,r]) || []))
const status: Record<string,[string,string]> = {
 'no-history':['无可用记录，未检测','No reusable trace'],'not-run':['未执行','Not run'],
 'storage-pending':['结果待写入数据库','Awaiting database write'], 'transport-interrupted':['传输中断','Transport interrupted'], running:['正在检测','Running'], complete:['完成','Complete'], partial:['部分完成','Partial'], failed:['失败','Failed'], success:['成功','Passed'], cancelled:['已取消','Cancelled'], timeout:['超时','Timed out'], interrupted:['已中断','Interrupted'], insufficient:['样本不足','Too few samples'], refused:['连接被拒绝','Connection refused'], permission:['权限不足','Permission denied'], unavailable:['无法检测','Unavailable'], unapproved:['未获准','Not approved'], referenced:['引用历史','Reused history'], reached:['已到达','Reached'], unconfirmed:['终点未确认','Endpoint unconfirmed'], budget:['流量预算不足','Budget exceeded']
}
const name = (s:string) => status[s] ? t(...status[s]) : s
const regions = 'BJ TJ HE SX NM LN JL HL SH JS ZJ AH FJ JX SD HA HB HN GD GX HI CQ SC GZ YN XZ SN GS QH NX XJ'.split(' ')
const zhRegions = '北京 天津 河北 山西 内蒙古 辽宁 吉林 黑龙江 上海 江苏 浙江 安徽 福建 江西 山东 河南 湖北 湖南 广东 广西 海南 重庆 四川 贵州 云南 西藏 陕西 甘肃 青海 宁夏 新疆'.split(' ')
const enRegions = 'Beijing Tianjin Hebei Shanxi Inner_Mongolia Liaoning Jilin Heilongjiang Shanghai Jiangsu Zhejiang Anhui Fujian Jiangxi Shandong Henan Hubei Hunan Guangdong Guangxi Hainan Chongqing Sichuan Guizhou Yunnan Tibet Shaanxi Gansu Qinghai Ningxia Xinjiang'.replaceAll('_','~').split(' ').map(v=>v.replaceAll('~',' '))
const regionName=(id:string)=>t(zhRegions[regions.indexOf(id)]||id,enRegions[regions.indexOf(id)]||id)
const regionList=computed(()=>['JX',...(catalog.value?.Regions||regions).filter(x=>x!=='JX')])
const carriers=['telecom','unicom','mobile']
const groups = [ ['华北','North','TJ HE SX NM'], ['东北','Northeast','LN JL HL'], ['华东','East','JS ZJ AH FJ SD'], ['中南','Central & South','HA HB HN GX HI'], ['西南','Southwest','CQ SC GZ YN XZ'], ['西北','Northwest','SN GS QH NX XJ'] ]
const expanded=ref<string[]>([])
const featured=['JX','GD','SH','BJ']
function toggleGroup(k:string){expanded.value=expanded.value.includes(k)?expanded.value.filter(v=>v!==k):[...expanded.value,k]}
const visibleRegions=computed(()=>new Set([...featured,...groups.filter(g=>expanded.value.includes(g[0])).flatMap(g=>g[2].split(' '))]))
function eligible(r?:Result){return !!r && r.Status==='success' && r.Attempts.length===(r.Planned||5) && r.Attempts.filter(x=>x.MS!=null).length>(r.Planned||5)/2 && !r.Attempts.some(x=>x.Failure==='cancelled') && r.Finished!==false}
function resultText(r:Result){
 return eligible(r)&&r.Median!=null ? r.Median.toFixed(1)+' ms' : name(r.Status)+' · '+r.Attempts.length+'/'+(r.Planned||5)
}
function heat(r:Result|undefined){return !r?'empty':!eligible(r)||r.Median==null?'bad':r.Median>=200?'warm':r.Median>=150?'mid':'good'}

let tick=0, mounted=false, seq=0, loading=0, lastRead=0
function refreshVisible(){
 if (!document.hidden && !loading && !waiting.value) void reload()
}
function poll(){
 if (running.value || runs.value.some(r=>r.State==='storage-pending') || Date.now()-lastRead>=60000) refreshVisible()
}
function mock() {
 catalog.value={ Regions:regions,Carriers:carriers,Targets:[] }
 const results:Result[]=regions.flatMap((province,i)=>carriers.map((carrier,j)=>{
  const ms=145+i*1.5+j*7
  const silent=province==='BJ' && carrier==='mobile'
  return {ID:province+'-'+carrier,Province:province,Carrier:carrier,Protocol:'tcp',Family:'IPv4',Attempts:Array.from({length:5},()=>({MS:silent?null:ms,Failure:silent?'timeout':''})),Median:silent?null:ms,Status:silent?'failed':'success'}
 })).filter(x=>!(x.Province==='YN'&&x.Carrier==='unicom')&&!(x.Province==='NX'&&x.Carrier==='telecom'))
 runs.value=[{ID:'demo',Mode:'national',Family:'IPv4',Protocol:'tcp',State:'partial',Configured:91,Started:1766178300,Ended:1766178360,Results:results,Network:{Congestion:'bbr',DefaultQueue:'fq',TCPReceive:'4096 131072 16777216',TCPSend:'4096 16384 16777216'}}]
}
async function reload(loadCatalog=false) {
 if (demo) {mock();return}
 const v=++seq, u=endpoint.value
 loading=v
 try {
  const next=await api<Run[]>(u)
  if(v!==seq || u!==endpoint.value)return
  runs.value=next
  if(loadCatalog) {
   const c=await api<Catalog>(u+'&catalog=1')
   if(u===endpoint.value){catalog.value=c;if(c.Remote&&mode.value==='common')mode.value='national'}
  }
 } catch {if(v===seq)error.value=t('当前节点体检不可用','Health checks unavailable for this node')} finally {if(loading===v){loading=0;lastRead=Date.now()}}
}
async function submit(action:string) {
 if (demo || waiting.value) return
 const node=props.node, u=endpoint.value
 const id=action==='cancel'?running.value?.ID:action==='delete'?(matches(deleteKey.value)?deleteKey.value?.id:undefined):report.value?.ID
 const retry=action==='retry'
 const peers=[...new Set(batchNodes.value)].filter(n=>n!==node)
 const batch = action==='start' && mode.value==='national' && peers.length ? crypto.randomUUID() : ''
 const nodes=batch?[node,...peers]:[node]
 if(action!=='start'&&action!=='retry-batch'&&!id)return
 waiting.value=true;error.value=''
 try {
  if(action==='delete'||action==='cancel'){
   await api(u,{Action:action,ID:id})
  }else if(action==='retry-batch'){
   await startBatch(failedBatch.value.slice(),u)
  }else if(retry){
   await startBatch([{node,payload:{Action:'start',Token:crypto.randomUUID(),RetryOf:id}}],u)
  }else{
   const options={...(!batch&&catalog.value?.PublicServices?{PublicServices:true}:{}),...(directory.value&&!batch?{UseDirectory:consent.value,Region:area.value}:{}),Action:'start',...(batch?{Batch:batch}:{}),Mode:mode.value,Family:family.value,Protocol:protocol.value,Routes:catalog.value?.Remote||batch?'skip':routes.value,...(!batch&&!catalog.value?.Remote&&routes.value==='deep'?{RouteIDs:[...routeIDs.value]}:{}),External:!batch&&queries.value,Bandwidth:batch?[]:[...bandwidth.value],AcceptBandwidth:!batch&&acceptBandwidth.value,Targets:mode.value==='custom'?[...ids.value]:[]}
   await startBatch(nodes.map(n=>({node:n,payload:{...options,Token:crypto.randomUUID()}})),u)

  }
  if(u===endpoint.value){deleteKey.value=undefined; await reload()}
 } catch(e) {if(u===endpoint.value)error.value=e instanceof Error?e.message:t('操作失败','Action failed')}
 finally{waiting.value=false}
}
async function startBatch(calls:{node:string;payload:Record<string,unknown>}[],u:string){
 const results=await Promise.allSettled(calls.map(async ({node,payload})=>{
  const r=await api<Run>('/api/health?node='+encodeURIComponent(node),payload)
  if(!r?.ID || payload.Batch&&r.Batch!==payload.Batch)throw Error(t('结果不属于本批','Response does not belong to this batch'))
  return r
 }))
 if(u!==endpoint.value)return
 const local=results[calls.findIndex(x=>x.node===props.node)]
 if(local?.status==='fulfilled')selected.value=local.value.ID
 const failures=results.flatMap((r,i)=>r.status==='rejected'&&calls[i]?[{...calls[i]!,reason:String(r.reason)}]:[])
 failedBatch.value=failures.filter(x=>!!x.payload.Batch)
 error.value=failures.map(x=>x.node+': '+x.reason).join(' · ')
}

function exportReport() {
 const r=report.value
 if(!r)return
 const safe={Mode:r.Mode,Family:r.Family,Protocol:r.Protocol,State:r.State,Stats:r.Stats,Started:r.Started,Ended:r.Ended,LatencyTargets:r.Configured,MatrixCoverage:r.Coverage?.length,Network:r.Network,Results:r.Results.map(({ID,...rest})=>rest),Paths:r.Paths?.map(x=>({Mode:x.Mode,Source:x.Source,Status:x.Status,Quality:x.Trace?.Quality,Tier:x.Tier,ObservedAt:x.Trace?.At,Visible:x.Trace?.Visible,Attempts:x.Trace?.Attempts})),External:r.External?.map(x=>({Kind:x.Kind,Region:x.Region,Status:x.Status,Family:x.Family,Protocol:x.Protocol,MeasuredAt:x.MeasuredAt,Mapping:x.Mapping,Origin:x.BGP?.Origin,Speed:x.Speed}))}
 previewKey.value={node:props.node,id:r.ID}
 preview.value=JSON.stringify(safe,null,2)
}
function downloadReport(){
 if(!preview.value||!matches(previewKey.value))return
 const url=URL.createObjectURL(new Blob([preview.value],{type:'application/json'}))
 const a=document.createElement('a');a.href=url;a.download='vpslens-health.json';a.click()
 setTimeout(()=>URL.revokeObjectURL(url),1000)
}
function delta(r:Result) {
 const p=comparing.value
 if(!p || !comparable.value || r.Median==null)return ''
 const other=p.Results.find(x=>x.ID===r.ID)
 if(other?.Median==null || !eligible(r)||!eligible(other)||r.Family!==other.Family||r.Protocol!==other.Protocol)return ''
 return (r.Median-other.Median).toFixed(1)+' ms'
}
watch([()=>props.node,()=>report.value?.ID],()=>{detailID.value='';deleteKey.value=undefined;previewKey.value=undefined;preview.value=''})
watch(peer,async(n)=>{previous.value='';peerRuns.value=[];if(!n||demo)return;try{const rs=await api<Run[]>('/api/health?node='+encodeURIComponent(n));if(peer.value===n)peerRuns.value=rs}catch{}})
watch(()=>props.node,()=>{runs.value=[];selected.value='';previous.value='';catalog.value=undefined;detailID.value='';ids.value=[];expanded.value=[];batchNodes.value=[];failedBatch.value=[];peer.value='';peerRuns.value=[];queries.value=false;bandwidth.value=[];acceptBandwidth.value=false;routes.value='reference';error.value='';if(mounted)void reload(true)})
watch([mode,protocol,family,()=>props.node],()=>{consent.value=false;if(routes.value==='matrix'&&!directory.value)routes.value='reference';ids.value=[];routeIDs.value=[];batchNodes.value=[]})
onMounted(()=>{mounted=true;void reload(true);if(!demo){tick=window.setInterval(poll,2500);document.addEventListener('visibilitychange',refreshVisible)}})
onUnmounted(()=>{mounted=false;seq++;window.clearInterval(tick);document.removeEventListener("visibilitychange",refreshVisible)})

const formats=['PNG','HTML','TXT'] as const
function share(format:typeof formats[number]){
 if(!matches(previewKey.value)||!preview.value)return
 const r=JSON.parse(preview.value) as Run
 const lines=['VPSLens  /  '+stamp(r.Started),r.Family+'  ·  '+r.Protocol+'  ·  '+name(r.State),'',t('延迟 · 中位数','Latency · median')]
 r.Results.forEach((m,i)=>lines.push([m.Province||'#'+(i+1),m.Carrier,m.Median==null?name(m.Status):m.Median.toFixed(1)+' ms'].join('  ')))
 if(r.Paths?.length)lines.push('',t('回程 · 算法推断','Route estimates'))
 r.Paths?.forEach((p,i)=>{const q=(p as {Quality?:import('./client').Quality}).Quality;lines.push('#'+(i+1)+'  '+(q?q.Transit+' → '+q.Line:'—')+'  '+name(p.Status))})
 r.External?.forEach(x=>lines.push(x.Kind+'  '+name(x.Status)+(x.Speed&&x.Status==='success'?'  ↓'+rate(x.Speed.DownloadBytes,x.Speed.DownloadMS)+' ↑'+rate(x.Speed.UploadBytes,x.Speed.UploadMS)+' Mbps':'')))
 lines.push('','IP Geolocation by DB-IP · db-ip.com')
 const save=(file:Blob)=>{const url=URL.createObjectURL(file);const a=document.createElement('a');a.href=url;a.download='vpslens-report.'+format.toLowerCase();a.click();setTimeout(()=>URL.revokeObjectURL(url),2000)}
 if(format==='PNG'){
 const c=document.createElement('canvas');c.width=840;c.height=84+lines.length*48;const g=c.getContext('2d');if(!g)return
 g.fillStyle='#102948';g.fillRect(0,0,c.width,c.height)
 lines.forEach((s,i)=>{g.fillStyle=i===0?'#7bf4df':'#f3f7ff';g.font=i===0?'bold 34px sans-serif':'26px sans-serif';g.fillText(s,32,55+i*48,770)})
 c.toBlob(b=>{if(b)save(b)});return
 }
 let text=lines.join('\n')
 if(format==='HTML'){
 const pre=document.createElement('pre');pre.textContent=text
 text='<meta charset=utf-8><meta name="viewport" content="width=device-width"><title>VPSLens</title><style>pre{white-space:pre-wrap;font:16px/1.8 system-ui;color:#143564}</style>'+pre.outerHTML+'<a href="https://db-ip.com" rel="noreferrer">IP Geolocation by DB-IP</a>'
 }
 save(new Blob([text],{type:format==='HTML'?'text/html':'text/plain'}))
}
const tab=ref(0), showForm=ref(false), order=ref('all')
const tabs=[t('概览','Home'),t('延迟','RTT'),t('回程','Routes'),t('测速','Speed'),t('网络','Info')]
const externalRows=computed(()=>(report.value?.External||[]).filter(x=>(x.Kind==='bandwidth')===(tab.value===3)))
const rate=(bytes:number,ms:number)=>ms>0?(bytes*0.008/ms).toFixed(1):'—'
function sampleStats(r:Result){
 const a=r.Attempts.flatMap(x=>x.MS==null?[]:[x.MS])
 if(!a.length)return t('无有效样本','No valid samples')
 const jitter=a.slice(1).reduce((n,x,i)=>n+Math.abs(x-a[i]!),0)
 a.sort((x,y)=>x-y)
 return [t('平均','Mean')+' '+(a.reduce((x,y)=>x+y,0)/a.length).toFixed(1),'Min '+a[0]!.toFixed(1),'Max '+a[a.length-1]!.toFixed(1),'P95 '+a[Math.ceil(.95*a.length)-1]!.toFixed(1),t('抖动','Jitter')+' '+(a.length>1?(jitter/(a.length-1)).toFixed(1):'—')].join(' · ')+' ms'
}
const ordered=computed(()=>{
 const rank=(id:string)=>Math.max(...carriers.map(c=>lookup.value.get(id+'/'+c)?.Median??-1))
 const a=regionList.value
 if(tab.value!==1)return a
 if(order.value==='slow')return [...a].sort((x,y)=>rank(y)-rank(x))
 return order.value==='issues'?a.filter(id=>rank(id)>=200||carriers.some(c=>!eligible(lookup.value.get(id+'/'+c)))):a
})
watch(()=>props.node,()=>{tab.value=0;showForm.value=false})
</script>

<template>
<section class="card health" aria-labelledby="health-title">
 <div class="row"><button class="link" @click="emit('back')">{{ t('‹ 返回','‹ Back') }}</button><h2 id="health-title">{{ t('网络体检','Network health') }}</h2></div>
 <p v-if="demo">{{ t('仅为模拟数据，不发送探测。','Simulated data only. No probes are sent.') }}</p>
 <p v-if="error" class="bad" role="alert">{{ error }}</p>
 <button v-if="failedBatch.length" :disabled="waiting" @click="submit('retry-batch')">{{t('仅重试未启动节点','Retry only nodes that did not start')}}</button>
<button class="link" v-if="!demo&&!running" @click="showForm=!showForm">{{showForm?t('收起选项','Hide options'):t('选择体检项目','Configure check')}}</button> <form v-if="showForm&&!demo && !running && (!catalog?.Remote || catalog?.Ready)" class="health-controls" @submit.prevent="submit('start')">
  <div v-if="!catalog?.Remote"><button class="link" type="button" @click="preset(false)">{{t('快速体检','Quick')}}</button> · <button type="button" class="link" @click="preset(true)">{{t('完整体检','Full')}}</button><p>{{t('可自定义项目。外部查询及流量另行勾选确认。','Customize below. Confirm optional lookups and transfers separately.')}}</p></div>
  <label>{{ t('模式','Mode') }}<select v-model="mode"><option v-if="!catalog?.Remote" value="common">{{ t('常用目标','Common targets') }}</option><option value="national">{{ t('全国三网','National matrix') }}</option><option value="custom">{{ t('自定义','Custom') }}</option></select></label>
  <label>{{ t('地址族','Address family') }}<select v-model="family"><option>IPv4</option><option>IPv6</option></select></label>
  <label>{{ t('测量协议','Protocol') }}<select v-model="protocol"><option value="tcp">{{ t('TCP 建连','TCP connect') }}</option><option value="icmp">ICMP</option></select></label>
  <fieldset v-if="mode==='custom'"><legend>{{t('选择已批准目标','Select approved targets')}}</legend><label v-for="x in targets" :key="x.ID"><input v-model="ids" :value="x.ID" type="checkbox">{{x.Alias}}</label><p v-if="!targets.length">{{t('无对应目标','No matching targets')}}</p></fieldset>
  <label v-if="!catalog?.Remote">{{t('回程路径','Return path')}}<select v-model="routes"><option v-if="directory" value="matrix">{{t('四地三网 · TCP + UDP','Four regions · TCP + UDP')}}</option><option value="reference">{{t('引用 15 分钟内匹配记录','Reuse matching trace within 15 min')}}</option><option value="skip">{{t('跳过','Skip')}}</option><option value="retest">{{t('逐条检测一次','Measure each once')}}</option><option value="deep" v-if="catalog?.ReturnTargets?.length">{{t('选点深测（每点三次）','Deep check (three runs per target)')}}</option></select></label>
  <fieldset v-if="!batchNodes.length && routes==='deep' && !catalog?.Remote"><legend>{{t('选择一至两个回程目标','Choose one or two return targets')}}</legend><label v-for="x in catalog?.ReturnTargets?.filter(x=>x.Family===family)" :key="x.ID"><input type="checkbox" :value="x.ID" v-model="routeIDs">{{x.ID}}</label></fieldset>
  <fieldset v-if="!directory && mode==='national'  && nodes.some(x=>x!==node)"><legend>{{t('同批增加节点（仅延迟）','Add nodes to this batch (latency only)')}}</legend>
   <label v-for="x in nodes.filter(x=>x!==node)" :key="x"><input v-model="batchNodes" type="checkbox" :value="x">{{x}}</label>
   <p>{{t('同批只比较目标、地址族和协议一致且五分钟内启动的报告。','Only compare matching target sets, address families and protocols started within five minutes of each other.') }}</p>
  </fieldset>
  <fieldset v-if="!batchNodes.length && (catalog?.Queries || catalog?.Bandwidth?.length)"><legend>{{t('可选外部服务（默认关闭）','Optional external services (off by default)')}}</legend>
   <p v-if="catalog?.PublicServices">{{t('可选公开服务 · ipify、RIPEstat、Google STUN。外部服务可见出口 IP。测速仅选有权使用的节点，最多三个。','Optional ipify, RIPEstat and Google STUN queries disclose egress IP. Select up to three permitted transfer sites.')}}</p><label v-if="catalog?.Queries"><input type="checkbox" v-model="queries">{{t('允许已配置的出口、BGP 和 STUN 查询；服务方可见出口地址','Allow configured egress, BGP and STUN lookups; providers can see the egress address')}}</label>
   <label v-for="x in catalog?.Bandwidth" :key="x.ID"><input type="checkbox" v-model="bandwidth" :disabled="bandwidth.length>=3&&!bandwidth.includes(x.ID)" :value="x.ID">{{t('带宽','Bandwidth')}} · {{x.ID}} {{x.Region}}</label>
   <p v-if="bandwidth.length">{{5*bandwidth.length}} MiB · {{t('应用层双向传输，外加协议开销。公开站点上传仅校验 HTTP 响应。','Application payload plus overhead. Public uploads use HTTP status, not byte receipts.')}}</p><label v-if="bandwidth.length"><input type="checkbox" v-model="acceptBandwidth">{{t('确认每个端点下载 4 MiB、上传 1 MiB（另计协议开销）','Confirm 4 MiB download + 1 MiB upload per endpoint (plus protocol overhead)')}}</label>
  </fieldset>
  <fieldset v-if="directory"><legend>{{t('省级目录 · 31 × 3','Regional directory · 31 × 3')}}</legend>
<label v-if="routes==='matrix'">{{t('北京、上海、广州及','Beijing, Shanghai, Guangzhou plus')}}<select v-model="area"><option v-for="p in regions.filter(x=>!['BJ','SH','GD'].includes(x))" :key="p" :value="p">{{regionName(p)}}</option></select></label>
<label><input type="checkbox" v-model="consent">{{t('使用 Zstatic 公开目录做个人连通性测试，目标可见 VPS 出口 IP。仅对通过地址和运营商检查的目标进行 10 次 TCP 建连。地区来自目录，未独立核验。','Use the Zstatic directory for personal connectivity tests. Targets see the VPS IP. Up to 10 TCP connects per validated carrier endpoint. Regions are directory labels.')}}</label>
</fieldset><p v-else>{{ t('由 VPS 发起。仅对已批准目标发包，每个端点最多 5 次。','The VPS sends up to 5 probes per approved endpoint.') }}</p>
  <button type="submit" :disabled="waiting || (directory&&!consent) || (mode==='national'&&!directory&&!targets.some(x=>x.Province)) || (mode==='custom' && !ids.length) || (!batchNodes.length && routes==='deep' && (routeIDs.length<1 || routeIDs.length>2)) || (!!bandwidth.length && !acceptBandwidth)">{{ t('开始体检','Start check') }}</button>
 </form>
 <p v-if="catalog?.Remote && !catalog?.Ready">{{t('此 Agent 尚未启用体检。既有监控不受影响。','This agent has not enabled health checks. Monitoring is unchanged.')}}</p>
 <div v-if="running" role="status"><p>{{ t('关掉页面后继续。','This keeps running after the page closes.') }} {{running.Stats?.Done ?? running.Results.filter(x=>x.Attempts.length===5).length}} / {{running.Stats?.Configured ?? running.Configured}}</p><button :disabled="waiting" @click="submit('cancel')">{{t('停止并保留','Stop and keep results')}}</button></div>
 <div v-if="report" class="health-report">
<nav class="quality-nav"><button v-for="(text,i) in tabs" :key="i" :aria-pressed="tab===i" @click="tab=i">{{text}}</button></nav>
<div class="quality-summary" v-if="tab===0"><b>{{node}} · {{stamp(report.Started)}}</b><div><span v-for="(n,i) in [report.Results.filter(eligible).length,report.Paths?.filter(x=>x.Status==='reached').length||0,report.Stats?.Unconfirmed||0]" :key="i">{{[t('延迟通过','Passed'),t('回程到达','Reached'),t('待确认','Unconfirmed')][i]}}<strong>{{n}}</strong></span></div></div>  <div class="row"><label>{{t('历史报告','History')}} <select v-model="selected"><option value="">{{t('最新','Latest')}}</option><option v-for="r in runs" :key="r.ID" :value="r.ID">{{stamp(r.Started)}} · {{name(r.State)}}</option></select></label><button @click="exportReport">{{t('导出脱敏 JSON','Export redacted JSON')}}</button></div>
  <div v-if="preview"><textarea readonly :value="preview" :aria-label="t('脱敏预览','Redacted preview')"></textarea><button @click="downloadReport">{{t('下载预览内容','Download preview')}}</button><button v-for="f in formats" :key="f" @click="share(f)">{{f}}</button><button @click="preview=''">{{t('关闭预览','Close preview')}}</button></div>
  <label v-if="!demo && nodes.some(x=>x!==node)">{{t('对比节点','Compare node')}} <select v-model="peer"><option value="">{{t('本机历史','This node history')}}</option><option v-for="x in nodes.filter(x=>x!==node)" :key="x">{{x}}</option></select></label>
  <label v-if="(peer?peerRuns:runs).some(x=>x.ID!==report?.ID)">{{ t('对比报告','Compare report') }} <select v-model="previous"><option value="">{{t('不对比','None')}}</option><option v-for="r in (peer?peerRuns:runs).filter(x=>x.ID!==report?.ID)" :key="r.ID" :value="r.ID">{{stamp(r.Started)}}</option></select></label>
  <p v-if="comparing && !comparable">{{t('目标、协议、地址族或发起时间不一致；仅显示并列结果，不排名。','Targets, protocol, family, or start time do not match. Shown side by side without ranking.')}}</p>
  <ul v-if="comparing"><li v-for="x in comparing.Results" :key="x.ID">{{x.ID}} · {{resultText(x)}}</li></ul>
  <p>{{ name(report.State) }} · {{stamp(report.Started)}} · {{ report.Family }} · {{ report.Protocol==='tcp'?t('TCP 建连','TCP connect'):'ICMP' }}</p>
  <p>{{t('本次总项目','Total checks')}} {{report.Stats?.Configured ?? report.Configured}} · {{t('成功','Passed')}} {{report.Stats ? report.Stats.Done-report.Stats.Failed-(report.Stats.Unconfirmed||0) : report.Results.filter(x=>x.Status==='success' && x.Attempts.length===5).length}} · {{t('未成功','Not passed')}} {{report.Stats?.Failed ?? report.Results.filter(x=>x.Status!=='success'&&x.Attempts.length===5).length}}<span v-if="report.Stats?.Unexecuted"> · {{t('未执行完','Not finished')}} {{report.Stats.Unexecuted}}</span><span v-if="report.Stats?.Budget"> · {{t('预算不足','Budget blocked')}} {{report.Stats.Budget}}</span><span v-if="report.Stats?.Unconfirmed"> · {{t('终点未确认','Endpoint unconfirmed')}} {{report.Stats.Unconfirmed}}</span></p>
  <p v-if="report.Mode==='national'">{{t('矩阵已配置','Configured matrix cells')}} {{report.Coverage?.length ?? report.Configured}}<span> · {{t('未配','Unconfigured')}} {{93-(report.Coverage?.length ?? report.Configured)}}</span></p>
  <div class="health-grid">
<template v-if="tab===0||tab===1">  <div v-if="report.Mode==='national'"><div v-if="tab===1"><select v-model="order" :aria-label="t('筛选','Filter')"><option value="all">{{t('全部地区','All regions')}}</option><option value="issues">{{t('高延迟或缺测','Slow or missing')}}</option><option value="slow">{{t('延迟降序','Slowest first')}}</option></select></div><div v-else class="health-regions"><button v-for="g in groups" :key="g[0]" :aria-expanded="expanded.includes(g[0])" @click="toggleGroup(g[0])">{{t(g[0],g[1])}} {{expanded.includes(g[0])?'−':'+'}}</button></div><table>
   <thead><tr><th>{{t('地区','Region')}}</th><th>{{t('电信','Telecom')}}</th><th>{{t('联通','Unicom')}}</th><th>{{t('移动','Mobile')}}</th></tr></thead>
   <tbody><tr v-for="region in ordered" v-show="tab===1||visibleRegions.has(region)" :key="region"><th scope="row">{{regionName(region)}}</th><td v-for="carrier in carriers" :key="carrier" :class="heat(lookup.get(region+'/'+carrier))">
    <button v-if="lookup.get(region+'/'+carrier)" class="link" @click="detailID=lookup.get(region+'/'+carrier)!.ID">{{resultText(lookup.get(region+'/'+carrier)!)}} <small v-if="lookup.get(region+'/'+carrier) && delta(lookup.get(region+'/'+carrier)!)">{{delta(lookup.get(region+'/'+carrier)!)}}</small></button>
    <span v-else>{{report.Coverage?.some(x=>x.Province===region&&x.Carrier===carrier)?t('已配置／本次无结果','Configured / no result in this run'):t('未配／无结果','Not configured / no result')}}</span>
   </td></tr></tbody>
  </table></div>
  <ul v-else><li v-for="r in report.Results" :key="r.ID"><button class="link" @click="detailID=r.ID">{{r.ID}} · {{resultText(r)}} <small v-if="delta(r)">{{delta(r)}}</small></button></li></ul></template>
  <aside>
   <section v-if="details && tab<2" aria-live="polite"><h3>{{details.ID}} · {{name(details.Status)}}</h3><p>{{details.Attempts.length}}/{{details.Planned||5}} · {{t('有效样本','Valid samples')}} {{details.ValidSamples ?? details.Attempts.filter(a=>a.MS!=null).length}}<span v-if="details.Median!=null"> · {{t('中位数','Median')}} {{details.Median.toFixed(1)}} ms</span></p><p>{{sampleStats(details)}}</p><ol><li v-for="(a,i) in details.Attempts" :key="i">{{a.MS==null?name(a.Failure):a.MS.toFixed(1)+' ms'}}</li></ol><button @click="detailID=''">{{t('关闭详情','Close details')}}</button></section>
<p v-if="tab===2&&report.Paths?.some(x=>x.Mode==='matrix')">{{t('四地三网 · 实际执行','Regional routes · executed')}} {{report.Paths.filter(x=>x.Source==='live').length}} / 24</p>
<p v-if="tab===2&&!report.Paths?.length">{{t('本次未测回程','No routes measured')}}</p><template v-if="tab===0||tab===2">   <h3 v-if="report.Paths?.length">{{t('回程线路','Return routes')}}</h3>
   <details v-for="x in report.Paths" :key="x.ID"><summary>{{x.ID}} <b v-if="x.Trace?.Quality">{{x.Trace.Quality.Transit}} → {{x.Trace.Quality.Raw || x.Trace.Quality.Line}}</b> · {{name(x.Status)}} <span v-if="x.Source==='history'">{{t('引用历史','Reused history')}}<template v-if="x.Trace?.At"> · {{stamp(x.Trace.At)}}</template></span> <span v-if="x.Tier && !x.Trace?.Quality">{{x.Tier.endsWith('gia')?t('疑似 CN2 GIA','Suspected CN2 GIA'):t('疑似 CN2 GT','Suspected CN2 GT')}}</span></summary>
<p v-if="x.CacheError">{{t('写入日常记录失败','Could not cache trace')}}</p>
<p v-if="x.Trace?.Quality">{{t('算法推断 · 原始判定','Inferred · Original')}} {{x.Trace.Quality.Raw}} <span v-if="x.Trace.Quality.Line!==x.Trace.Quality.Raw">{{t('旧版同批调整已忽略','Historical batch adjustment ignored')}}</span> · <a href="https://db-ip.com" rel="noreferrer">IP Geolocation by DB-IP</a></p>
<p v-if="x.Trace?.Hops?.length" v-for="h in x.Trace?.Hops">{{h.TTL}} · {{h.Address||'＊'}} {{h.AS?'AS'+h.AS:''}} {{h.MS!=null?h.MS.toFixed(1)+' ms':''}}</p>    <p v-if="x.Trace">{{t('国际段','International')}} {{x.Trace?.Details?.International||t('未知','Unknown')}} · {{t('入口','Entrance')}} {{x.Trace?.Details?.Entrance||t('未知','Unknown')}} · {{t('接入网','Access')}} {{x.Trace?.Details?.Access||t('未知','Unknown')}}</p>
    <p v-if="x.Trace?.LegacyEvidence">{{t('旧记录来源（入口精度未核实）','Legacy source (handoff precision not verified)')}} · {{x.Trace.LegacyEvidence.Source}} {{x.Trace.LegacyEvidence.Revision}}</p>
    <p v-if="x.Trace?.Reinterpretation">{{t('按当前目录重算，不是原观测','Reinterpreted with the current catalog, not the original observation')}} · {{stamp(x.Trace.Reinterpretation.InterpretedAt)}} · {{x.Trace.Reinterpretation.Details.Entrance||t('未知','Unknown')}} · {{x.Trace.Reinterpretation.Details.Source}} {{x.Trace.Reinterpretation.Details.Revision}} <span v-if="x.Trace.Reinterpretation.Details.Conflict">{{t('证据冲突','Conflicting evidence')}}</span></p>
    <p v-if="x.Trace?.Details?.LastVisible">{{t('末段可见','Last visible')}} · {{x.Trace.Details.LastVisible}}</p>
    <p v-for="(v,i) in x.Observations" :key="i">{{v?.At ? stamp(v.At) : ''}} · {{v?.Details?.International || t('未知','Unknown')}} · {{v?.Details?.Source}} {{v?.Details?.Revision}} · {{v?.Visible}} {{t('可见跳','visible hops')}} · {{v?.Attempts?.map(a=>a.Method+' '+name(a.Status)).join(' / ')}}</p>
    <p v-for="a in x.Trace?.Attempts" :key="a.Method">{{a.Method}} · {{name(a.Status)}} · {{a.Visible}} {{t('可见跳','visible hops')}}</p>
   </details></template>
<template v-if="tab===3||tab===4">   <h3>{{tab===3?t('国内测速与国际互联','Domestic and global transfers'):t('出口与网络信息','Network metadata')}}</h3>
   <p v-if="!externalRows.length">{{t('本次无结果，请检查项目选择及节点配置','No results. Check selection and endpoint configuration.')}}</p>
   <p v-for="(x,i) in externalRows" :key="i">{{x.Kind}} · {{x.ID}} · {{x.Region}} · {{x.Protocol}} · {{x.MeasuredAt?stamp(x.MeasuredAt):""}} · {{name(x.Status)}} <span v-if="x.Mapping">{{x.Mapping}}</span> <span v-if="x.BGP">AS{{x.BGP.Origin}} · {{x.BGP.Prefix}} {{x.Holder}} <template v-if="x.Neighbours">{{t('可见相邻 AS','Visible AS neighbours')}} {{x.Neighbours}}</template></span><span v-if="x.Speed&&x.Status==='success'">↓ {{rate(x.Speed.DownloadBytes,x.Speed.DownloadMS)}} Mbps · ↑ {{rate(x.Speed.UploadBytes,x.Speed.UploadMS)}} Mbps · ↓ {{x.Speed.DownloadBytes}} B / {{x.Speed.DownloadMS.toFixed(0)}} ms · ↑ {{x.Speed.UploadBytes}} B / {{x.Speed.UploadMS.toFixed(0)}} ms</span></p></template>
<template v-if="tab===4">   <h3>{{t('本机网络配置','Local network settings')}}</h3>
   <dl><template v-if="report.Network.MTU"><dt>{{t('活动网卡最小 MTU','Minimum active interface MTU')}}</dt><dd>{{report.Network.MTU}}</dd></template><dt>{{t('拥塞算法','Congestion control')}}</dt><dd>{{report.Network.Congestion||t('未知','Unknown')}}</dd><dt>{{t('默认队列（非网卡实测）','Default queue (not measured NIC queue)')}}</dt><dd>{{report.Network.DefaultQueue||t('未知','Unknown')}}</dd><dt>{{t('TCP 收 / 发缓冲区','TCP receive / send buffers')}}</dt><dd>{{report.Network.TCPReceive||'—'}} / {{report.Network.TCPSend||'—'}}</dd></dl></template>
  </aside>
  </div>
  <p v-if="!demo && report.State!=='running'"><button v-if="!catalog?.Remote && (report.Results.some(x=>!eligible(x)) || !!report.SelectedIDs?.some(id=>!report.Results.some(x=>x.ID===id)))" :disabled="waiting || !!running" @click="submit('retry')">{{t('只重测失败项','Retry failed items')}}</button><button v-if="!matches(deleteKey)" @click="deleteKey={node,id:report.ID}">{{t('删除报告','Delete report')}}</button><button v-else :disabled="waiting" @click="submit('delete')">{{t('确认删除','Confirm deletion')}}</button></p>
 </div>
</section>
</template>

<style scoped>
.health h2{font-size:1.2rem}.health-controls,.health-report{display:grid;gap:.75rem}.health-controls label{display:inline-flex;flex-wrap:wrap;gap:.35rem;align-items:center}.health button,.health select{min-height:44px}.health table{width:100%;text-align:center;table-layout:fixed;font-size:.85rem}.health th,.health td{padding:.25rem;overflow-wrap:anywhere}.health table .link{overflow-wrap:anywhere;display:block;width:100%}.health small{display:block}.health-regions{display:flex;flex-wrap:wrap;gap:.25rem;margin:.3rem 0}.health td{border-radius:.4rem}.health .good{background:#20875c22}.health .warm{background:#ba750226}.health .bad{background:#bf4d3426}.health .empty{opacity:.72}
@media(min-width:840px){.health-grid{display:grid;grid-template-columns:minmax(0,1.5fr) minmax(0,1fr);gap:1rem}.health-controls{grid-template-columns:repeat(3,minmax(0,1fr))}}

.quality-nav{position:sticky;top:0;display:flex;background:Canvas;color:CanvasText;z-index:2;border-radius:12px;overflow:hidden}
.quality-nav button{flex:1;min-width:0;font-size:.83rem;padding:2px;background:transparent;color:inherit;border:0}
.quality-nav [aria-pressed=true]{color:white;background:#185ac6}
.quality-summary{background:linear-gradient(125deg,#132e56,#1352a1);color:white;padding:15px;border-radius:16px}
.quality-summary div{display:grid;grid-template-columns:repeat(3,minmax(0,1fr));gap:6px;margin-top:12px;font-size:.82rem}
.quality-summary strong{display:block;font-size:1.35rem}
.health td.mid{background:#e4eeff;color:#154a9b}.health td.mid button{color:inherit}
.health-report,.health-grid,.health-grid>*{min-width:0;overflow-wrap:anywhere}
</style>
