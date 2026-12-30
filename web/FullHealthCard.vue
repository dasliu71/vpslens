<script setup lang="ts">
import { computed, nextTick, onMounted, onUnmounted, ref, watch } from 'vue'
import { paintHealthShare } from './health-share'
import { api, stamp, type Quality } from './client'
import { routeQualityText } from './route-quality'
import { language } from './language'
import LatestHealthReport from './LatestHealthReport.vue'

type Run = { ID:string; Started:number; Updated:number; Ended:number; Stage:number; Done:number; Total:number; Bytes:number; State:string; StopReason?:string; StopInterfaceBytes?:string }
type Evidence = {
  Stage:number; Slot:string; Local?:{ MTU:number; Congestion?:string; Queue?:string; TCPReceive?:number[]; TCPSend?:number[]; Packet?:{ Protocol:string; IPv4Bytes:number; ExactEcho:boolean; ExactPortUnreachable?:boolean; Loopback:boolean; Status:string } }
  Latency?:{ Province:string; Carrier:string; Stats:{ Median?:number|null; P95?:number|null; Valid:number; Attempts:number; Mean?:number|null; Min?:number|null; Max?:number|null; VariationMS?:number|null; FailureRate?:number|null }}
  Route?:{ Province:string; Carrier:string; Protocol:string; Status:string; Reached:boolean; Visible:number; At?:number; Quality?:Quality; AS?: number[]; Access?:string; Backbone?:string; EntranceVerified?:boolean; ConflictingEvidence?:boolean; Hops?:{ TTL:number; AS?:number; RTTMS?:number }[] }
}
type HistoryRow={ID:string; State:string; Started:number; Ended:number; WireBytes:number}
type Change={Province:string; Carrier:string; MedianMS:number; P95MS:number; FailurePoints:number}
type Comparison={Available:boolean; Reason:string; Previous?:HistoryRow; Latency?:Change[]}
type Reply = { Ready:boolean; InterfaceCeiling?:number; Unavailable?:string; Run?:Run; Evidence?:Evidence[]; Comparison?:Comparison }
const demo = __DEMO__
const props=defineProps<{nodeName?:string;remote?:boolean}>()
const emit=defineEmits<{visible:[boolean]}>()
const state=ref<Reply>()
const visible=computed(()=>!!(state.value?.Ready || state.value?.Run || state.value?.Unavailable))
watch(visible,show=>emit("visible",show))
const pending=ref(false)
const confirm=ref<HTMLDialogElement>()
const stopConfirm=ref<HTMLDialogElement>()
let stopRunId: string | undefined
const imagePreview=ref<HTMLDialogElement>()
const shareCanvas=ref<HTMLCanvasElement>()
const imageReady=ref(false)
const message=ref('')
const report=ref<Evidence[]>()
const reportHeading=ref<HTMLElement>()
const reportSurface=ref<HTMLElement>()
const latestMode=ref(false)
const reportPane=ref('')
const expanded=ref(false)
const selectedReport=ref<Run>()
const reportChange=ref<Comparison>()
const history=ref<HistoryRow[]>()
const showHistory=ref(false)
const peak=ref(true)
const days=ref(7)
let sequence=0, historySequence=0
const filterQuery=()=> '&days='+days.value+'&peak='+(peak.value?'1':'0')
function ms(n?:number|null){ return n==null ? '–' : n.toFixed(1)+' ms' }
function percent(n?:number|null){ return n==null ? '–' : n.toFixed(1)+'%' }

function carrierName(value?:string){
  if (value==='telecom') return t('电信','Telecom')
  if (value==='unicom') return t('联通','Unicom')
  if (value==='mobile') return t('移动','Mobile')
  return ''
}
const regionLabels: Record<string,[string,string]>={ JX:['江西','Jiangxi'], BJ:['北京','Beijing'], SH:['上海','Shanghai'], GD:['广东','Guangdong'], ZJ:['浙江','Zhejiang'], SC:['四川','Sichuan'] }
const regionName=(value:string)=>regionLabels[value]?t(...regionLabels[value]):value
function routeStatus(value:string){
  switch(value){
    case 'reached': return t('已到达','Reached')
    case 'endpoint-only': return t('终点已连接，逐跳未确认','Endpoint connected; intermediate hops unconfirmed')
    case 'unconfirmed': return t('终点未确认','Endpoint unconfirmed')
    case 'not-run': return t('未执行','Not run')
    case 'cancelled': return t('已停止','Cancelled')
    case 'tool-timeout': return t('工具超时','Tool timed out')
    case 'tool-failed': return t('工具失败','Tool failed')
    default: return t('无逐跳证据','No visible hop evidence')
  }
}
async function openReport(id:string,moveFocus=true,latest=false){
  const seq=++sequence
  message.value=''
  try{
    const result=await api<Reply>(endpoint+sep+'report=1&compare=1&id='+encodeURIComponent(id)+filterQuery())
    if(seq!==sequence || result.Run?.ID!==id) return
    report.value=(result.Evidence ?? []).filter(row=>row.Stage>=1 && row.Stage<=3)
    selectedReport.value=result.Run
    reportChange.value=result.Comparison
    if(moveFocus||latestMode.value!==latest) reportPane.value=''
    latestMode.value=latest
    expanded.value=true
    await nextTick()
    if(seq!==sequence) return
    const dialog=reportSurface.value
    if(latest && dialog instanceof HTMLDialogElement && !dialog.open) dialog.showModal()
    if(moveFocus){
      const heading=latest?dialog?.querySelector<HTMLElement>('#health-latest-title'):reportHeading.value
      heading?.focus({preventScroll:true})
      if(!latest) heading?.scrollIntoView({block:'nearest'})
    }
  }catch{if(seq===sequence)message.value=t('报告暂不可读','Could not read report')}
}
function toggleReport(){
  const id=state.value?.Run?.ID
  if(expanded.value && latestMode.value && selectedReport.value?.ID===id) { closeLatest(); return }
  if(id) void openReport(id,true,true)
}
function closeLatest(){
  if(!latestMode.value||!expanded.value) return
  ++sequence
  expanded.value=false
  reportPane.value=''
  void nextTick(()=>document.querySelector<HTMLElement>('[aria-controls="health-full-report"]')?.focus({preventScroll:true}))
}
function selectPane(pane:string){reportPane.value=reportPane.value===pane?'':pane}

async function loadHistory(){
  const seq=++historySequence
  try{
    const rows=await api<HistoryRow[]>(endpoint+sep+'history=1'+filterQuery())
    if(seq===historySequence)history.value=rows
  }catch{if(seq===historySequence)message.value=t('历史记录暂不可读','Could not read history')}
}
function toggleHistory(){
  showHistory.value=!showHistory.value
  if(showHistory.value) void loadHistory()
}
watch([peak,days],()=>{
  if(showHistory.value) void loadHistory()
  if(expanded.value && selectedReport.value) void openReport(selectedReport.value.ID,false,latestMode.value)
})
function delta(value:number){return (value>0?'+':'')+value.toFixed(1)}
function diffReason(reason?:string){
  if(reason==='outside-peak')return t('这次不在完整晚高峰时段。','This run was not fully within the evening window.')
  if(reason==='no-measurement-identity')return t('旧记录没有同目标和测量条件标识。','This older record does not identify a comparable test setup.')
  if(reason==='current-incomplete')return t('本次未完成，不计算差值。','This run did not finish; no deltas are shown.')
  if(reason==='insufficient-comparable-samples')return t('可比较样本不足。','Too few comparable samples.')
  return t('这段时间没有同目标、同测量条件的完整记录。','No complete run with the same measurement conditions in this window.')
}
function exportReport(){
  if(!expanded.value || !selectedReport.value || !report.value?.length) return
  // Only the API's redacted numeric evidence; no record identifier,
  // configuration, hostname, authentication data, or client upload.
  const r=selectedReport.value
  const file=new Blob([JSON.stringify({Schema:1,Started:r.Started,Ended:r.Ended,State:r.State,WireBytes:r.Bytes,StopReason:r.StopReason,StopInterfaceBytes:r.StopInterfaceBytes,Evidence:report.value},null,2)],{type:'application/json'})
  downloadBlob(file,'vpslens-network-check.json')
}
function downloadBlob(file:Blob,name:string){
  const payload=URL.createObjectURL(file)
  const a=document.createElement('a')
  a.href=payload;a.download=name;a.click()
  window.setTimeout(()=>URL.revokeObjectURL(payload),3000)
}
async function previewImage(){
  const selected=selectedReport.value
  if(!expanded.value || !selected || !report.value?.length) return
  imageReady.value=false
  imagePreview.value?.showModal()
  await nextTick()
  if(!shareCanvas.value) return
  const groups=stages.value.map(label=>({label,lines:[] as string[]}))
  for(const row of report.value){
    const s=groups[row.Stage-1]
    if(!s) continue
    if(row.Local){
      s.lines.push('MTU '+row.Local.MTU)
      if(row.Local.Congestion || row.Local.Queue) s.lines.push([row.Local.Congestion,row.Local.Queue].filter(Boolean).join(' · '))
      if(row.Local.Packet){
        const p=row.Local.Packet
        s.lines.push(p.Protocol+' · '+p.IPv4Bytes+' B · '+(p.Loopback?t('仅回环','Loopback only'):
         p.ExactEcho?t('完整回显','Full echo'):p.ExactPortUnreachable?t('目标确认收到 UDP 探测包','Target confirmed UDP probe receipt'):t('目标收包未确认','Target receipt unconfirmed')))
      }
    }else if(row.Latency){
      const r=row.Latency
      s.lines.push(regionName(r.Province)+' · '+carrierName(r.Carrier)+' · '+ms(r.Stats.Median)+' · P95 '+ms(r.Stats.P95)+' · '+r.Stats.Valid+'/'+r.Stats.Attempts)
    }else if(row.Route){
      const r=row.Route
      s.lines.push(regionName(r.Province)+' · '+carrierName(r.Carrier)+' · '+r.Protocol.toUpperCase()+' · '+(r.Quality ? routeQualityText(r.Quality)+' · ' : '')+routeStatus(r.Status)+' · '+r.Visible+' '+t('跳','hops'))

    }
  }
  try{
    paintHealthShare(shareCanvas.value,'VPSLens · '+t('网络体检','Network check'),stamp(selected.Ended||selected.Started)+' · '+displayState(selected.State),groups,
      window.matchMedia('(prefers-color-scheme: dark)').matches)
    imageReady.value=true
  }catch{imagePreview.value?.close();message.value=t('暂时无法生成长图','Could not generate the report image')}
}
function saveImage(){
  if(!imageReady.value || !imagePreview.value?.open) return
  shareCanvas.value?.toBlob(blob=>{
    if(blob) downloadBlob(blob,'vpslens-network-check.png')
    else message.value=t('未能保存长图','Could not save the report image')
  },'image/png')
}
const t=(zh:string,en:string)=>language==='en'?en:zh
const stages=computed(()=>[
  t('基础信息','Network information'),t('重点延迟','Regional latency'),t('三网回程','Return routes')
])
const active=computed(()=>state.value?.Run?.State==='running')
const threeActions=computed(()=>!!state.value?.Run && !!state.value.Ready && !active.value)
function displayState(value?:string){
  switch(value){
    case 'complete':return t('已完成','Completed')
    case 'partial':return t('部分完成','Partial results')
    case 'cancelled':return t('已停止','Stopped')
    case 'interrupted':return t('重启中断，保留已有进度','Interrupted; progress saved')
    case 'failed':return t('检测失败','Check failed')
    default:return ''
  }
}
function guardStop(run?:Run) {
  if (!run?.StopReason) return ''
  const size=(Number(run.StopInterfaceBytes || 0)/1e6).toFixed(1)
  return (run.StopReason==='interface-budget'
    ? t('达到网卡总流量保护阈值，已停止发起探测。','The interface traffic guard stopped new probes.')
    : t('网卡流量计量异常，已停止发起探测。','Interface accounting failed; new probes were stopped.'))
    + ' ' + t('最后有效读数（含同期正常业务）：','Last valid reading (includes concurrent traffic): ') + size + ' MB'
}
const stateText=computed(()=>displayState(state.value?.Run?.State))
const endpoint=props.remote ? '/api/remote-full?node='+encodeURIComponent(props.nodeName||'') : '/api/health/full'
const sep=props.remote?'&':'?'
let timer=0, reading=false
async function refresh(){
  if (reading || document.hidden) return
  reading=true
  try {state.value=await api<Reply>(endpoint)} catch {if(props.remote){state.value={Ready:false,Unavailable:'offline'}}else if (state.value) message.value=t('暂时无法读取进度','Could not read progress')}
  finally {reading=false}
}
function requestStop(){
  stopRunId=state.value?.Run?.ID
  if(active.value && stopRunId) stopConfirm.value?.showModal()
}
async function action(kind:'start'|'cancel'){
  if (pending.value) return
  const id=kind==='start' ? crypto.randomUUID() : stopRunId
  if (!id || (kind==='cancel' && (!active.value || id!==state.value?.Run?.ID))) return
  pending.value=true
  message.value=''
  confirm.value?.close()
  stopConfirm.value?.close()
  try {await api(endpoint,{Action:kind,ID:id,Confirm:kind==='start'})}
  catch {message.value=t('请求未确认，正在重新读取进度','Request not confirmed; reloading progress')}
  finally {pending.value=false;await refresh()}
}
onMounted(()=>{
  void refresh()
  timer=window.setInterval(()=>void refresh(),4000)
  document.addEventListener('visibilitychange',refresh)
})
onUnmounted(()=>{
  emit('visible',false)
  window.clearInterval(timer)
  document.removeEventListener('visibilitychange',refresh)
})
</script>

<template>
  <section v-if="visible" class="card health-full" aria-labelledby="health-full-title">
    <div class="row health-full-heading">
      <h2 id="health-full-title"><svg width="18" height="18" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" aria-hidden="true"><path d="M12 3l8 4v5c0 4.5-4 7.7-8 9-4-1.3-8-4.5-8-9V7l8-4Z"/><path d="m8.5 12 2.5 2.5 4.5-5"/></svg>{{ t('网络体检','Network check') }}</h2>
      <span v-if="active || stateText" class="pill health-full-status" :class="{quiet:!active && state?.Run?.State!=='complete'}">{{ active ? t('进行中','Running') : stateText }}</span>
    </div>
    <small v-if="remote">{{nodeName}} · {{t('在该节点执行并保存报告','Runs and saves reports on this node')}}</small>
    <small v-if="demo">{{ t('模拟报告，不发起探测。','Simulated report; no probes are sent.') }}</small>
    <div v-if="active && state?.Run" role="status">
      <p>{{ stages[state.Run.Stage-1] || t('旧版体检','Legacy check') }} · {{ state.Run.Total ? state.Run.Done + '/' + state.Run.Total : t('准备中','Preparing') }}</p>
      <progress v-if="state.Run.Total" :value="state.Run.Done" :max="state.Run.Total" />
      <p>{{ t('网卡双向流量（含同期业务）','Interface traffic (includes concurrent traffic)') }} {{ (state.Run.Bytes/1e6).toFixed(1) }} MB</p>
      <p class="health-full-note">{{ t('关闭页面也会继续运行。','The check keeps running if you close this page.') }}</p>
      <div class="health-full-stop"><button :disabled="pending" class="health-full-control health-full-danger" @click="requestStop">{{ t('停止本次体检','Stop this check') }}</button></div>
    </div>
    <template v-else>
      <p v-if="state?.Run" class="health-full-note">{{ t('最近一次','Last check') }} · {{ stamp(state.Run.Ended || state.Run.Started) }}</p>
      <p v-if="state?.Run?.StopReason">{{ guardStop(state.Run) }}</p>
      <p v-if="!state?.Run && !state?.Unavailable">{{ t('还没有完整体检记录。体检仅手动运行。','No full check yet. Checks only run when you start them.') }}</p>
      <small v-if="state?.Unavailable">{{ state.Unavailable==='offline' ? t('远程完整体检未连接，请检查探针版本和本机策略。','Full checks offline. Check the remote agent and its local policy.') : state.Unavailable==='remote-budget-exceeded' ? t('远端体检须保留 64 MiB 接口上限。','Remote checks require a 64 MiB interface ceiling.') : state.Unavailable==='approval-unavailable' ? t('尚未配置有效的本机探测目标，历史报告仍可查看。','No valid local diagnostic targets. Saved reports are still available.') : state.Unavailable==='executor-unavailable' ? t('探测工具或流量计量未准备好，历史报告仍可查看。','Probe or metering preflight did not pass. Saved reports are still available.') : t('本次体检未获准开始，历史报告仍可查看。','A new run is not admitted. Saved reports are still available.') }}</small>
    </template>
    <div v-if="state?.Run || state?.Ready" class="health-full-actions" :class="{'health-full-three':threeActions}">
      <button v-if="state?.Run && !active" :class="threeActions ? 'dashboard-card-action' : 'health-full-control health-full-primary'" :aria-expanded="expanded && selectedReport?.ID===state.Run.ID" aria-controls="health-full-report" @click="toggleReport">{{ expanded && selectedReport?.ID===state.Run.ID ? t('收起报告','Hide report') : t('最新报告','Latest report') }}</button>
      <button v-if="state?.Ready && !active" :disabled="pending" :class="threeActions ? 'dashboard-card-action' : 'health-full-control health-full-primary'" @click="confirm?.showModal()">{{ state?.Run ? t('开始体检','New check') : t('开始完整体检','Start full check') }}</button>
      <button v-if="state?.Run" :class="threeActions ? 'dashboard-card-action' : 'health-full-control'" :aria-expanded="showHistory" aria-controls="health-full-history" @click="toggleHistory">{{ t('体检历史','Check history') }}</button>
    </div>
    <div v-if="showHistory" id="health-full-history" class="health-full-history">
      <h3>{{ t('体检历史','Check history') }}</h3>
      <div class="health-full-pair" role="group" :aria-label="t('时间范围','History window')">
        <button v-for="n in [7,30]" :key="n" class="health-full-control" :aria-pressed="days===n" @click="days=n">{{ t('近 '+n+' 天','Last '+n+' days') }}</button>
      </div>
      <label class="health-full-control health-full-filter"><input type="checkbox" v-model="peak"> {{ t('只看北京时间 20–23 点','Only 20:00–23:00 Beijing time') }}</label>
      <p v-if="history && !history.length">{{ t('这段时间没有体检记录。','No checks in this window.') }}</p>
      <ul v-else>
        <li v-for="entry in history" :key="entry.ID">
          <button class="health-full-control health-full-history-row" @click="openReport(entry.ID)"><span>{{ stamp(entry.Ended || entry.Started) }}</span><span>{{ displayState(entry.State) }} <span aria-hidden="true">›</span></span></button>
        </li>
      </ul>
    </div>
    <component v-if="expanded && selectedReport" :is="latestMode?'dialog':'div'" ref="reportSurface" id="health-full-report" class="health-full-report"
      :class="{'health-full-latest':latestMode}" :aria-labelledby="latestMode?'health-latest-title':undefined" @cancel.prevent="closeLatest">
      <LatestHealthReport v-if="latestMode" :evidence="report" :node="nodeName||''" :time="stamp(selectedReport.Ended||selectedReport.Started)"
        :state="displayState(selectedReport.State)" :pane="reportPane" :can-compare="!!reportChange" :can-share="!!report?.length" @pane="selectPane" @close="closeLatest" />
      <template v-else>
        <h3 ref="reportHeading" tabindex="-1">{{ selectedReport.ID===state?.Run?.ID ? t('最新体检报告','Latest check report') : t('历史体检报告','Past check report') }}</h3>
        <p>{{ t('报告时间','Report time') }} · {{ stamp(selectedReport.Ended || selectedReport.Started) }}</p>
        <p v-if="selectedReport?.StopReason && selectedReport.ID !== state?.Run?.ID">{{ guardStop(selectedReport) }}</p>
        <p v-if="!report?.length">{{ t('这次没有可展示的测量记录。','No measurement records are available for this check.') }}</p>
      </template>
      <div v-show="!latestMode || reportPane==='detail'" :class="{'health-full-latest-pane':latestMode}">
      <p v-if="latestMode && selectedReport.StopReason">{{ guardStop(selectedReport) }}</p>
      <details v-for="stage in [3,2,1]" v-show="report?.some(row=>row.Stage===stage)" :key="stage">
        <summary>{{ stages[stage-1] }}</summary>
        <ul>
          <li v-for="row in report?.filter(entry=>entry.Stage===stage)" :key="row.Slot">
            <template v-if="row.Local">
              <strong>MTU {{ row.Local.MTU }}</strong>
              <span v-if="row.Local.Congestion || row.Local.Queue">{{ t('拥塞控制','Congestion control') }} {{ row.Local.Congestion || '–' }} · {{ t('队列','Queue') }} {{ row.Local.Queue || '–' }}</span>
              <span v-if="row.Local.TCPReceive || row.Local.TCPSend">{{ t('TCP 缓冲收／发','TCP buffers receive/send') }} {{ row.Local.TCPReceive?.join(' / ') || '–' }} · {{ row.Local.TCPSend?.join(' / ') || '–' }} B</span>
              <span v-if="row.Local.Packet">
                {{ row.Local.Packet.Protocol }} · {{ row.Local.Packet.IPv4Bytes }} B ·
                {{ row.Local.Packet.Loopback ? t('仅回环','Loopback only') :
                  row.Local.Packet.ExactEcho ? t('完整回显','Full echo') : row.Local.Packet.ExactPortUnreachable ? t('目标确认收到 UDP 探测包','Target confirmed UDP probe receipt') : t('目标收包未确认','Target receipt unconfirmed') }}
              </span>
            </template>
            <template v-if="row.Latency">
              <strong>{{ regionName(row.Latency.Province) }} · {{ carrierName(row.Latency.Carrier) }}</strong>
              <span>{{ ms(row.Latency.Stats.Median) }} · P95 {{ ms(row.Latency.Stats.P95) }} · {{ row.Latency.Stats.Valid }}/{{ row.Latency.Stats.Attempts }}</span>
              <small>{{ t('均值','Mean') }} {{ ms(row.Latency.Stats.Mean) }} · {{ t('极值','Min/max') }} {{ ms(row.Latency.Stats.Min) }} / {{ ms(row.Latency.Stats.Max) }} · {{ t('波动','Variation') }} {{ ms(row.Latency.Stats.VariationMS) }} · {{ t('失败率','Failure rate') }} {{ percent(row.Latency.Stats.FailureRate) }}</small>
            </template>
            <template v-if="row.Route">
              <strong>{{ regionName(row.Route.Province) }} · {{ carrierName(row.Route.Carrier) }} · {{ row.Route.Protocol.toUpperCase() }}</strong>
              <span>{{ routeStatus(row.Route.Status) }} · {{ row.Route.Visible }} {{ t('可见跳','visible hops') }}</span>
              <small v-if="row.Route.Quality" class="health-full-line">{{ t('算法推断','Inferred') }} · {{ routeQualityText(row.Route.Quality) }}</small>
              <small v-else-if="row.Route.Hops?.length && row.Route.Status!=='endpoint-only'">{{ t('此记录未保存线路判定','This report did not save a route classification') }}</small>
              <small v-if="row.Route.ConflictingEvidence">{{ t('逐跳证据有冲突，不能视为已核实线路','Conflicting hop evidence; route not verified') }}</small>
              <small v-else>{{ t('接入网','Access') }} {{ row.Route.Access || t('未确认','Unconfirmed') }} → {{ t('骨干迹象','Backbone evidence') }} {{ row.Route.Backbone==='CN2 clues' ? t('CN2 迹象','CN2 clues') : (row.Route.Backbone || t('未确认','Unconfirmed')) }} · {{ row.Route.EntranceVerified ? t('入境位置经证据核对','Ingress verified by evidence') : t('入境位置未确认','Ingress unconfirmed') }}</small>
              <small v-if="row.Route.AS?.length">{{ row.Route.AS.map(as=>'AS'+as).join(' → ') }}</small>
              <details v-if="row.Route.Hops?.length">
                <summary>{{ t('查看脱敏逐跳证据','View redacted hop evidence') }}</summary>
                <ul><li v-for="hop in row.Route.Hops" :key="hop.TTL">
                  TTL {{ hop.TTL }} · {{ hop.AS ? 'AS'+hop.AS : t('AS 未确认','AS unconfirmed') }} · {{ ms(hop.RTTMS) }}
                </li></ul>
              </details>
            </template>
          </li>
        </ul>
      </details>
      </div>
      <details v-if="reportChange" v-show="!latestMode || reportPane==='compare'" :open="latestMode ? true : undefined" :class="{'health-full-latest-pane':latestMode}">
        <summary>{{ t('与可比较的上次记录对照','Compare with prior matching run') }}</summary>
        <p v-if="!reportChange.Available">{{ diffReason(reportChange.Reason) }}</p>
        <template v-else>
          <p v-if="reportChange.Previous">{{ stamp(reportChange.Previous.Ended) }}</p>
          <ul><li v-for="r in reportChange.Latency" :key="r.Province+'/'+r.Carrier">
            {{ regionName(r.Province) }} · {{ carrierName(r.Carrier) }} · {{ t('中位数','Median') }} {{ delta(r.MedianMS) }} ms · P95 {{ delta(r.P95MS) }} ms · {{ t('失败率变化','Failure-rate change') }} {{ delta(r.FailurePoints) }} pp
          </li></ul>
        </template>
      </details>
      <details v-if="report?.length" v-show="!latestMode || reportPane==='share'" :open="latestMode ? true : undefined" :class="{'health-full-latest-pane':latestMode}">
        <summary>{{ t('分享和导出','Share and export') }}</summary>
        <div class="health-full-pair health-full-export">
          <button class="health-full-control" @click="previewImage">{{ t('预览脱敏长图','Preview redacted image') }}</button>
          <button class="health-full-control" @click="exportReport">{{ t('保存脱敏 JSON','Save redacted JSON') }}</button>
        </div>
      </details>
    </component>
    <p v-if="message" role="status">{{ message }}</p>
    <dialog ref="imagePreview" class="health-full-image" aria-labelledby="health-full-image-label">
      <h3 id="health-full-image-label">{{ t('脱敏长图预览','Redacted image preview') }}</h3>
      <p>{{ t('只保存到本地，不会上传。','Saved locally. Nothing is uploaded.') }}</p>
      <div class="health-full-image-scroll"><canvas ref="shareCanvas" /></div>
      <div class="health-full-pair health-full-dialog-actions">
        <button autofocus class="health-full-control" @click="imagePreview?.close()">{{ t('关闭预览','Close preview') }}</button>
        <button class="health-full-control health-full-primary" :disabled="!imageReady" @click="saveImage">{{ t('保存长图','Save image') }}</button>
      </div>
    </dialog>
    <dialog ref="confirm" class="health-full-confirm" aria-labelledby="health-full-confirm-label">
      <h3 id="health-full-confirm-label">{{ t('开始完整体检？','Start a full check?') }}</h3>
      <p>{{ t('将访问获准外部端点，可消耗流量并短时影响代理。关闭页面不会中止，回来可查看进度或停止。','This contacts approved external endpoints, uses data and may briefly affect proxy performance. Closing the page will not stop the check.') }}</p>
      <p v-if="state?.InterfaceCeiling">{{ t('网卡流量保护上限（含同期业务）：','Interface guard ceiling (includes concurrent traffic): ') }}{{ state.InterfaceCeiling/1048576 }} MiB</p>
      <div class="health-full-pair health-full-dialog-actions">
        <button autofocus type="button" class="health-full-control" @click="confirm?.close()">{{ t('返回','Back') }}</button>
        <button type="button" class="health-full-control health-full-primary" @click="action('start')">{{ t('确认开始','Start check') }}</button>
      </div>
    </dialog>
    <dialog ref="stopConfirm" class="health-full-confirm" aria-labelledby="health-full-stop-label">
      <h3 id="health-full-stop-label">{{ t('停止本次体检？','Stop this check?') }}</h3>
      <p>{{ t('不再发起新的探测，已完成的结果会保留。','No new probes will run. Completed results are kept.') }}</p>
      <div class="health-full-pair health-full-dialog-actions">
        <button autofocus type="button" class="health-full-control" @click="stopConfirm?.close()">{{ t('继续体检','Keep running') }}</button>
        <button type="button" class="health-full-control health-full-danger" :disabled="pending || !active" @click="action('cancel')">{{ t('确认停止','Stop check') }}</button>
      </div>
    </dialog>
  </section>
</template>

<style scoped>
.health-full { min-width: 0; overflow-wrap: anywhere }
.health-full-heading { gap: .6rem; min-height: 2.75rem }
.health-full-status { text-align:center; max-width:54% }
.health-full-note { color:var(--muted); font-size:.8125rem; margin:.35rem 0 .6rem }
.health-full progress { width: 100%; max-width: 24rem }
.health-full-actions, .health-full-pair { display:grid; gap:10px; align-items:stretch }
.health-full-actions { grid-template-columns:repeat(auto-fit,minmax(min(8rem,100%),1fr)) }
.health-full-actions.health-full-three { grid-template-columns:repeat(3,minmax(0,1fr)) }
.health-full-three .dashboard-card-action { padding-inline:5px; white-space:normal }
.health-full-actions, .health-full-export, .health-full-dialog-actions { margin-top:12px }
.health-full-pair { grid-template-columns:repeat(auto-fit,minmax(min(8rem,100%),1fr)) }
.health-full-control, .health-full-report summary {
  display:flex; align-items:center; justify-content:center; min-inline-size:44px; min-block-size:44px;
  max-inline-size:100%; border:1px solid var(--line); border-radius:12px; padding:8px 11px;
  color:var(--fg); background:var(--paper); font:inherit; font-size:.875rem; font-weight:600; text-align:center;
}
.health-full-control:focus-visible, .health-full-report summary:focus-visible { outline:2px solid var(--accent); outline-offset:2px }
.health-full-control:active, .health-full-report summary:active { background:var(--track) }
.health-full-primary { min-block-size:50px; background:#1457c9; color:#fff; border-color:#1457c9 }
.health-full-primary:active { background:#1649a3 }
.health-full-control[aria-pressed=true] { border-color:var(--accent); color:var(--accent) }
.health-full-danger { color:light-dark(#a12732,#ffadb3); background:light-dark(#fff2f2,#442631); border-color:currentColor }
.health-full-stop { border-top:1px solid var(--line); margin-top:12px; padding-top:12px }
.health-full-stop button, .health-full-history-row { width:100% }
.health-full-history, .health-full-report { border-top:1px solid var(--line); margin-top:14px; padding-top:12px }
.health-full-history h3, .health-full-report h3 { margin-bottom:10px; font-size:.9375rem }
.health-full-filter, .health-full-history-row { gap:10px; justify-content:flex-start; text-align:left }
.health-full-filter { margin-top:10px }
.health-full-history ul { list-style:none; margin:10px 0 0; padding:0; display:grid; gap:10px }
.health-full-history-row { justify-content:space-between }
.health-full-history-row span:last-child { color:var(--muted); text-align:end }
.health-full-report ul { margin:.25rem 0; padding-inline-start:1rem }
.health-full-report li { margin:.6rem 0 }
.health-full-report strong, .health-full-report li > span, .health-full-report li > small { display:block }
.health-full-report details { margin-block:0 10px }
.health-full-report li details { margin-top:8px }
.health-full-report summary { cursor:pointer; justify-content:space-between; gap:10px; text-align:start; list-style:none }
.health-full-report summary::-webkit-details-marker { display:none }
.health-full-report summary::after { content:''; width:7px; height:7px; border-inline-end:2px solid var(--muted); border-block-start:2px solid var(--muted); rotate:45deg; flex:none }
.health-full-report details[open] > summary::after { rotate:135deg }
.health-full-latest { width:min(calc(100% - 1.25rem), 65rem); max-height:92dvh; margin:auto; padding:clamp(12px,3vw,24px); border:1px solid var(--line); border-radius:18px; background:var(--paper); overflow-x:hidden }
.health-full-latest-pane { margin-top:12px }
.health-full-confirm { width:min(calc(100% - 2rem),24rem) }
.health-full-image { width:min(calc(100% - 2rem),38rem); max-height:85dvh }
.health-full-image-scroll { max-height:52dvh; overflow:auto }
.health-full-image canvas { display:block; width:100%; height:auto }
</style>
