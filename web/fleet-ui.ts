import { t } from './measure'
import type { Device, Route } from './client'
export const isBackup = (n?: Device) => !!n && ['备用','Backup'].includes(n.Role || '')
export function size(v?:number|null){
  if(v==null)return '—'
  const i=Math.min(5,Math.floor(Math.log10(Math.max(1,v))/3))
  return Number((v/1000**i).toFixed(2))+' '+['B','KB','MB','GB','TB','PB'][i]
}
export const orderNet=(s:string)=>/电信/.test(s)?0:/联通/.test(s)?1:/移动/.test(s)?2:3
export function latency(v?:number|null) {
  return v==null?'':v<=160?'fast':v<=220?'normal':v<=300?'slow':'high'
}
export function estimate(r?:Route) {
  if(!r)return '—'
  if(r.Conflict)return t('冲突','Conflict')
  const line=r.Quality?.Line
  if(!line)return '—'
  const display=line==='CN2GIA'?'CN2 GIA':/^\d{4,}$/.test(line)?'AS'+line:line
  return r.Reached ? display : '≈ '+display
}
