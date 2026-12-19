"""Optional pre-cutover check. No external network, proxy, redirect or secret output."""
import http.client
import json
from pathlib import Path
import stat
import sys
import time
from urllib.parse import urlencode


class CheckFailure(Exception):
    pass


def check(ok, message):
    if not ok:
        raise CheckFailure(message)


def verify(path=Path('/var/lib/vpslens/vpslens.db.key'), port=18765, require_network=True):
    info=path.lstat()
    check(stat.S_ISREG(info.st_mode) and not info.st_mode & 0o077, '检查密钥文件类型与私有权限')
    key=path.read_text().strip()
    check(len(key)>=32,'检查本机密钥')
    cookie=''
    def request(route, expected, body=None):
        conn=http.client.HTTPConnection('127.0.0.1',port,timeout=7)
        try:
            headers={'X-VPSLens':'1','Content-Type':'application/json'}
            if cookie:
                headers['Cookie']=cookie
            conn.request('GET' if body is None else 'POST','/api/'+route,
                         None if body is None else json.dumps(body).encode(),headers)
            response=conn.getresponse()
            check(response.status==expected,'接口 '+route.split('?')[0]+' 状态异常 '+str(response.status))
            raw=response.read()
            if route=='login':
                return response.getheader('Set-Cookie','').split(';',1)[0]
            return json.loads(raw) if expected==200 else None
        finally:
            conn.close()
    request('live',401)
    cookie=request('login',204,{'Key':key,'Remember':False})
    check(cookie.startswith('vs_device='),'登录会话未建立')
    try:
        start=request('live',200)
        check(len(start)==1,'检查单机名称和配置')
        print('PASS 匿名拒绝、登录和单机模式，等待 65 秒采集',flush=True)
        time.sleep(65)
        node=request('live',200)[0]
        check(node['Online'] and node['At']>=start[0]['At']+50,'实时采集停滞')
        if start[0]['Checked']:
            check(node['Checked']>start[0]['Checked'],'探测时间未推进')
        expected=['cpu','mem','disk']+(['rx','tx'] if require_network else [])
        check(all(node['Live'].get(k) is not None for k in expected),'检查 /proc 与 Interface 出口网卡')
        q=urlencode({'node':node['Name']})
        hist=request('history?'+q+'&metric=mem&range=24h',200)
        check(any(v['V'] is not None for v in hist['Points']),'缺少分钟样本')
        overview=request('overview?'+q,200)
        check(overview['Step']==900 and overview['To']-overview['From']==86340,'探测窗口异常')
        if require_network:
            check(overview['Usage']['Used'] is not None,'未采集到流量增量')
        print('PASS 实时指标、分钟历史和 24 小时窗口')
        for k in node.get('Unavailable') or []:
            print('待核实',k,'本机无法发起，检查权限或网络')
        for k,v in (node.get('Probes') or {}).items():
            print('探测',k,'未响应或失败' if v is None else '成功')
    finally:
        request('logout',204,{})
    request('live',401)
    print('PASS 退出会话已失效。目标归属、线路与外部 HTTPS 需另验。')


if __name__=='__main__':
    try:
        verify()
    except CheckFailure as err:
        sys.exit('检查未通过 · '+str(err))
    except Exception as err:
        sys.exit('检查中断 · '+type(err).__name__+' · 请检查本机服务、密钥权限与版本')
