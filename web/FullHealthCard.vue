<script setup lang="ts">
import { computed, nextTick, onMounted, onUnmounted, ref, watch } from 'vue'
import { paintHealthShare } from './health-share'
import { api, stamp } from './client'
import { language } from './language'

type Run = { ID:string; Started:number; Updated:number; Ended:number; Stage:number; Done:number; Total:number; Bytes:number; State:string }
type Evidence = {
  Stage:number; Slot:string; Local?:{ MTU:number; Congestion?:string; Queue?:string; TCPReceive?:number[]; TCPSend?:number[]; Packet?:{ Protocol:string; IPv4Bytes:number; ExactEcho:boolean; ExactPortUnreachable?:boolean; Loopback:boolean; Status:string } }
  Latency?:{ Province:string; Carrier:string; Stats:{ Median?:number|null; P95?:number|null; Valid:number; Attempts:number; FailureRate?:number|null }}
  Route?:{ Province:string; Carrier:string; Protocol:string; Status:string; Reached:boolean; Visible:number; AS?: number[]; Access?:string; Backbone?:string; EntranceVerified?:boolean; ConflictingEvidence?:boolean; Hops?:{ TTL:number; AS?:number; RTTMS?:number }[] }
  Speed?:{ Carrier?:string; Backup?:boolean; FailureReason?:string; Status:string; ObservedWireBytes:number; WireReliable:boolean; Upload?:{ ReceivedBytes:number; Duration:number; IPerf?:{BackupPortUsed?:boolean} }; Download?:{ ReceivedBytes:number; Duration:number; IPerf?:{BackupPortUsed?:boolean} } }
}
type HistoryRow={ID:string; State:string; Started:number; Ended:number; WireBytes:number}
type Change={Province:string; Carrier:string; MedianMS:number; P95MS:number; FailurePoints:number}
type Comparison={Available:boolean; Reason:string; Previous?:HistoryRow; Latency?:Change[]}
type Reply = { Ready:boolean; Unavailable?:string; Budget?:number; Run?:Run; Evidence?:Evidence[]; Comparison?:Comparison }
const emit=defineEmits<{visible:[boolean]}>()
const state=ref<Reply>()
const visible=computed(()=>!!(state.value?.Ready || state.value?.Run || state.value?.Unavailable))
watch(visible,show=>emit("visible",show))
const pending=ref(false)
const confirm=ref<HTMLDialogElement>()
const imagePreview=ref<HTMLDialogElement>()
const shareCanvas=ref<HTMLCanvasElement>()
const imageReady=ref(false)
const message=ref('')
const report=ref<Evidence[]>()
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
function rate(s?:{ ReceivedBytes:number; Duration:number; IPerf?:{BackupPortUsed?:boolean} }){
  return !s || s.Duration<=0 ? '–' : (s.ReceivedBytes*8000/s.Duration).toFixed(1)+' Mbps'
}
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
function coverage(stage:number){
  const ok=report.value?.filter(r=>r.Stage===stage && r.Speed?.Status==='complete' && r.Speed.Upload && r.Speed.Download)??[]
  if(stage===5)return t('双向有效 ','Bidirectional ')+ok.length+'/8'
  return ['telecom','unicom','mobile'].map(c=>carrierName(c)+' '+ok.filter(r=>r.Speed?.Carrier===c).length+'/2').join(' · ')
}
function speedDetail(s:NonNullable<Evidence['Speed']>){
  const reason=s.FailureReason
  const label=reason==='server-busy'?t('服务端繁忙','Server busy'):reason==='connection-reset'?t('连接被重置','Connection reset'):reason==='connect-failed'?t('连接失败','Connection failed'):''
  return [s.Backup?t('备用站','Backup'):'',s.Upload?.IPerf?.BackupPortUsed||s.Download?.IPerf?.BackupPortUsed?t('备用端口','Backup port'):'',speedStatus(s.Status),label].filter(Boolean).join(' · ')
}
function speedStatus(value:string){
  switch(value){
    case 'complete':return t('双向有效','Both directions valid')
    case 'not-approved':return t('站点未获准','Site not approved')
    case 'site-budget':return t('站点限额停止','Site budget stopped')
    case 'traffic-budget':return t('总流量接近上限','Total budget stop')
    case 'traffic-meter-unavailable':return t('流量计不可用','Unreliable traffic meter')
    case 'timeout':return t('检测超时','Timed out')
    case 'cancelled':return t('已停止','Stopped')
    case 'invalid-sample':return t('有效采样不足','Insufficient sample')
    case 'warmup-failed':return t('预热未完成','Warm-up failed')
    case 'sample-failed':return t('正式采样未达标','Measurement sample failed')
    case 'domestic-unavailable':return t('未测：无可用国内站点','Not tested: no available mainland sites')
    default:return t('测速失败','Measurement failed')
  }
}
async function openReport(id:string){
  const seq=++sequence
  message.value=''
  try{
    const result=await api<Reply>(endpoint+'?report=1&compare=1&id='+encodeURIComponent(id)+filterQuery())
    if(seq!==sequence || result.Run?.ID!==id) return
    report.value=result.Evidence ?? []
    selectedReport.value=result.Run
    reportChange.value=result.Comparison
    expanded.value=true
  }catch{if(seq===sequence)message.value=t('报告暂不可读','Could not read report')}
}
function toggleReport(){
  const id=state.value?.Run?.ID
  if(expanded.value && selectedReport.value?.ID===id) {++sequence;expanded.value=false;return}
  if(id) void openReport(id)
}
async function loadHistory(){
  const seq=++historySequence
  try{
    const rows=await api<HistoryRow[]>(endpoint+'?history=1'+filterQuery())
    if(seq===historySequence)history.value=rows
  }catch{if(seq===historySequence)message.value=t('历史记录暂不可读','Could not read history')}
}
function toggleHistory(){
  showHistory.value=!showHistory.value
  if(showHistory.value) void loadHistory()
}
watch([peak,days],()=>{
  if(showHistory.value) void loadHistory()
  if(expanded.value && selectedReport.value) void openReport(selectedReport.value.ID)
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
  const file=new Blob([JSON.stringify({Schema:1,Started:r.Started,Ended:r.Ended,State:r.State,WireBytes:r.Bytes,Evidence:report.value},null,2)],{type:'application/json'})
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
      s.lines.push(regionName(r.Province)+' · '+carrierName(r.Carrier)+' · '+r.Protocol.toUpperCase()+' · '+routeStatus(r.Status)+' · '+r.Visible+' '+t('跳','hops'))
    }else if(row.Speed){
      const r=row.Speed
      s.lines.push(r.Status==='domestic-unavailable' ? speedStatus(r.Status) :
        (carrierName(r.Carrier)||t('测速站','Test site'))+' '+row.Slot+' · '+speedDetail(r)+' · ↑ '+rate(r.Upload)+' / ↓ '+rate(r.Download))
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
  t('基础信息','Network information'),t('重点延迟','Regional latency'),t('三网回程','Return routes'),
  t('国内测速','Domestic throughput'),t('国际互联','International connectivity')
])
const active=computed(()=>state.value?.Run?.State==='running')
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
const stateText=computed(()=>displayState(state.value?.Run?.State))
const endpoint='/api/health/full'
let timer=0, reading=false
async function refresh(){
  if (reading || document.hidden) return
  reading=true
  try {state.value=await api<Reply>(endpoint)} catch {if (state.value) message.value=t('暂时无法读取进度','Could not read progress')}
  finally {reading=false}
}
async function action(kind:'start'|'cancel'){
  if (pending.value) return
  const id=kind==='start' ? crypto.randomUUID() : state.value?.Run?.ID
  if (!id) return
  pending.value=true
  message.value=''
  confirm.value?.close()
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
    <h2 id="health-full-title">{{ t('网络体检','Network check') }}</h2>
    <div v-if="active && state?.Run" role="status">
      <p>{{ stages[state.Run.Stage-1] }} · {{ state.Run.Total ? state.Run.Done + '/' + state.Run.Total : t('准备中','Preparing') }}</p>
      <progress v-if="state.Run.Total" :value="state.Run.Done" :max="state.Run.Total" />
      <p>{{ t('已用双向流量','Traffic used in both directions') }} {{ (state.Run.Bytes/1e6).toFixed(1) }} MB</p>
      <p v-if="state.Run.Bytes >= 8e9" role="alert">{{ t('已用双向流量达到 8 GB，系统会预留停止余量。','Combined traffic has reached 8 GB. The check keeps a stop reserve.') }}</p>
      <button :disabled="pending" class="link" @click="action('cancel')">{{ t('停止体检','Stop check') }}</button>
    </div>
    <template v-else>
      <p v-if="state?.Run">{{ stamp(state.Run.Ended || state.Run.Started) }} · {{ stateText }}</p>
      <p v-else>{{ t('还没有完整体检记录。体检仅手动运行。','No full check yet. Checks only run when you start them.') }}</p>
      <button v-if="state?.Run" class="link" :aria-expanded="expanded && selectedReport?.ID===state.Run.ID" @click="toggleReport">{{ expanded && selectedReport?.ID===state.Run.ID ? t('收起报告','Hide report') : t('查看报告','View report') }}</button>
      <small v-if="state?.Unavailable">{{ state.Unavailable==='daily-budget'?t('最近 24 小时剩余额度不足，额度恢复后可再次体检。','Not enough allowance in the rolling 24-hour window. Try after earlier checks expire.') : state.Unavailable==='approval-unavailable' ? t('没有有效的本机体检审批，历史报告仍可查看。','No valid local approval. Saved reports are still available.') : state.Unavailable==='executor-unavailable' ? t('探测工具或流量计量未准备好，历史报告仍可查看。','Probe or metering preflight did not pass. Saved reports are still available.') : t('本次体检未获准开始，历史报告仍可查看。','A new run is not admitted. Saved reports are still available.') }}</small>
      <button v-if="state?.Ready" :disabled="pending" class="link" @click="confirm?.showModal()">{{ t('开始完整体检','Start full check') }}</button>
    </template>
    <button v-if="state?.Run" class="link" :aria-expanded="showHistory" @click="toggleHistory">{{ t('体检历史','Check history') }}</button>
    <div v-if="showHistory" class="health-full-history">
      <label>{{ t('时间范围','History window') }}
        <select v-model.number="days"><option :value="7">{{ t('近 7 天','Last 7 days') }}</option><option :value="30">{{ t('近 30 天','Last 30 days') }}</option></select>
      </label>
      <label><input type="checkbox" v-model="peak"> {{ t('北京时间 20–23 时','20:00–23:00 Beijing time') }}</label>
      <p v-if="history && !history.length">{{ t('这段时间没有体检记录。','No checks in this window.') }}</p>
      <ul v-else>
        <li v-for="entry in history" :key="entry.ID">
          <button class="link" @click="openReport(entry.ID)">{{ stamp(entry.Ended || entry.Started) }} · {{ displayState(entry.State) }}</button>
        </li>
      </ul>
    </div>
    <div v-if="expanded && selectedReport" class="health-full-report">
      <p>{{ t('报告时间','Report time') }} · {{ stamp(selectedReport.Ended || selectedReport.Started) }}</p>
      <button v-if="report?.length" class="link" @click="previewImage">{{ t('预览脱敏长图','Preview redacted image') }}</button>
      <button v-if="report?.length" class="link" @click="exportReport">{{ t('保存脱敏 JSON','Save redacted JSON') }}</button>
      <details v-if="reportChange">
        <summary>{{ t('与可比较的上次记录对照','Compare with prior matching run') }}</summary>
        <p v-if="!reportChange.Available">{{ diffReason(reportChange.Reason) }}</p>
        <template v-else>
          <p v-if="reportChange.Previous">{{ stamp(reportChange.Previous.Ended) }}</p>
          <ul><li v-for="r in reportChange.Latency" :key="r.Province+'/'+r.Carrier">
            {{ regionName(r.Province) }} · {{ carrierName(r.Carrier) }} · {{ t('中位数','Median') }} {{ delta(r.MedianMS) }} ms · P95 {{ delta(r.P95MS) }} ms · {{ t('失败率变化','Failure-rate change') }} {{ delta(r.FailurePoints) }} pp
          </li></ul>
        </template>
      </details>
      <p v-if="!report?.length">{{ t('这次没有可展示的测量记录。','No measurement records are available for this check.') }}</p>
      <details v-for="(title,index) in stages" v-show="report?.some(row=>row.Stage===index+1)" :key="title">
        <summary>{{ title }}<small v-if="index===3 || index===4"> · {{ coverage(index+1) }}</small></summary>
        <ul>
          <li v-for="row in report?.filter(entry=>entry.Stage===index+1)" :key="row.Slot">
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
            </template>
            <template v-if="row.Route">
              <strong>{{ regionName(row.Route.Province) }} · {{ carrierName(row.Route.Carrier) }} · {{ row.Route.Protocol.toUpperCase() }}</strong>
              <span>{{ routeStatus(row.Route.Status) }} · {{ row.Route.Visible }} {{ t('可见跳','visible hops') }}</span>
              <small v-if="row.Route.ConflictingEvidence">{{ t('证据冲突，未归类线路','Conflicting evidence; route not classified') }}</small>
              <small v-else>{{ t('接入网','Access') }} {{ row.Route.Access || t('未确认','Unconfirmed') }} → {{ t('骨干迹象','Backbone evidence') }} {{ row.Route.Backbone==='CN2 clues' ? t('CN2 迹象','CN2 clues') : (row.Route.Backbone || t('未确认','Unconfirmed')) }} · {{ row.Route.EntranceVerified ? t('入境位置经证据核对','Ingress verified by evidence') : t('入境位置未确认','Ingress unconfirmed') }}</small>
              <small v-if="row.Route.AS?.length">{{ row.Route.AS.map(as=>'AS'+as).join(' → ') }}</small>
              <details v-if="row.Route.Hops?.length">
                <summary>{{ t('查看脱敏逐跳证据','View redacted hop evidence') }}</summary>
                <ul><li v-for="hop in row.Route.Hops" :key="hop.TTL">
                  TTL {{ hop.TTL }} · {{ hop.AS ? 'AS'+hop.AS : t('AS 未确认','AS unconfirmed') }} · {{ ms(hop.RTTMS) }}
                </li></ul>
              </details>
            </template>
            <template v-if="row.Speed?.Status==='domestic-unavailable'"><strong>{{ speedStatus(row.Speed.Status) }}</strong></template>
            <template v-else-if="row.Speed">
              <strong>{{ carrierName(row.Speed.Carrier) || t('测速站','Test site') }} {{ row.Slot }}</strong>
              <span>{{ t('上传','Upload') }} {{ rate(row.Speed.Upload) }} · {{ t('下载','Download') }} {{ rate(row.Speed.Download) }}</span>
              <small>{{ speedDetail(row.Speed) }}<template v-if="row.Speed.WireReliable"> · {{ t('接口双向差值','Interface delta') }} {{ (row.Speed.ObservedWireBytes/1e6).toFixed(2) }} MB</template></small>
            </template>
          </li>
        </ul>
      </details>
    </div>
    <p v-if="message" role="status">{{ message }}</p>
    <dialog ref="imagePreview" class="health-full-image" aria-labelledby="health-full-image-label">
      <h3 id="health-full-image-label">{{ t('脱敏长图预览','Redacted image preview') }}</h3>
      <p>{{ t('只保存到本地，不会上传。','Saved locally. Nothing is uploaded.') }}</p>
      <div class="health-full-image-scroll"><canvas ref="shareCanvas" /></div>
      <button class="link" @click="imagePreview?.close()">{{ t('关闭预览','Close preview') }}</button>
      <button class="link" :disabled="!imageReady" @click="saveImage">{{ t('保存长图','Save image') }}</button>
    </dialog>
    <dialog ref="confirm" class="health-full-confirm">
      <h3>{{ t('开始完整体检？','Start a full check?') }}</h3>
      <p>{{ t('将访问获准外部端点，可消耗流量并短时影响代理。关闭页面不会中止，回来可查看进度或停止。','This contacts approved external endpoints, uses data and may briefly affect proxy performance. Closing the page will not stop the check.') }}</p>
      <p v-if="state?.Budget">{{ t('本次双向预算','Bidirectional budget') }}: {{ (state.Budget/1e9).toFixed(2) }} GB</p>
      <button type="button" class="link" @click="confirm?.close()">{{ t('返回','Back') }}</button>
      <button type="button" class="link" @click="action('start')">{{ t('确认开始','Confirm') }}</button>
    </dialog>
  </section>
</template>

<style scoped>
.health-full { min-width: 0; overflow-wrap: anywhere }
.health-full progress { width: 100%; max-width: 24rem }
.health-full-confirm { width: min(calc(100% - 2rem), 24rem); color: inherit }
.health-full button { min-height: 2.75rem }
.health-full-image { width:min(calc(100% - 2rem), 38rem); max-height:85dvh }
.health-full-image-scroll { max-height:52dvh; overflow:auto }
.health-full-image canvas { display:block; width:100%; height:auto }
.health-full-history label { display:block; margin:.4rem 0 }
.health-full-report ul, .health-full-history ul { margin: .25rem 0; padding-inline-start: 1rem }
.health-full-report li { margin: .6rem 0 }
.health-full-report strong, .health-full-report span, .health-full-report small { display:block }
</style>
