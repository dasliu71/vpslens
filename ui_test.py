"""Run from source root after make build. Requires Chromium and Playwright."""
from playwright.sync_api import sync_playwright
import json, math, os, secrets, sqlite3, tempfile, time, subprocess, socket
from pathlib import Path
from urllib.request import Request,build_opener,ProxyHandler
from urllib.parse import quote
def port():
    with socket.socket() as s:
        s.bind(('127.0.0.1',0))
        return s.getsockname()[1]
def test():
    Path('screenshots').mkdir(exist_ok=True)
    with tempfile.TemporaryDirectory() as work:
        http=build_opener(ProxyHandler({}))
        p=port()
        closed=port()
        base=f'http://127.0.0.1:{p}'
        key=secrets.token_hex(32)
        node="Aurora Demo"
        data={"Name":"开发测试","Targets":{"本机测试":f"127.0.0.1:{p}","关闭端口":f"127.0.0.1:{closed}"},"Agents":{node:key},"Plans":{node:{"ResetDay":1,"LimitGB":1000,"ExpiresOn":time.strftime('%Y-%m-%d',time.localtime(time.time()+23*86400))}}}
        Path(work,'test.json').write_text(json.dumps(data))
        proc=subprocess.Popen([str(Path('vpslens').resolve()),'-config','test.json','-port',str(p)],cwd=work)
        try:
            for _ in range(120):
                if Path(work,'vpslens.db.key').exists():break
                time.sleep(.05)
            login=Path(work,'vpslens.db.key').read_text().strip()
            with sync_playwright() as pw:
                browser=pw.chromium.launch(executable_path=os.getenv('CHROMIUM'),args=['--no-sandbox','--disable-gpu','--no-proxy-server'])
                page=browser.new_page(viewport={'width':390,'height':844},locale='zh-CN',is_mobile=True,has_touch=True,device_scale_factor=2,timezone_id='Asia/Shanghai')
                errors=[]
                page.on('pageerror',lambda e:errors.append(str(e)))
                page.on('console',lambda msg:errors.append(msg.text) if msg.type=='error' and '401' not in msg.text else None)
                page.set_default_timeout(4500)
                page.goto(base)
                page.locator('input[type=password]').fill(login)
                page.locator('form button').click()
                page.locator('.hostcard',has_text='开发测试').click()
                page.wait_for_selector('.probe')
                assert '连接失败' in page.locator('.network').inner_text()
                assert '近 24 小时' in page.locator('.legend').inner_text()
                assert '本月流量' in page.locator('.flow').inner_text()
                page.locator('.probe',has_text='本机测试').click()
                page.wait_for_selector('.plot')
                assert page.locator('nav .chosen').inner_text()=='24 小时'
                page.get_by_text('完成').click()
                page.wait_for_timeout(120)
                targets=['tcp/示例电信','tcp/示例联通','tcp/示例移动','tcp/本机 443']
                latest=dict(zip(targets,[158.1,171.2,184.7,.21]))
                if time.time()%60>47:time.sleep(61-time.time()%60)
                now=int(time.time());end=now//60*60
                def report(at,probes):
                    payload=dict(Info=dict(Cores=2,Kernel="6.1",Arch='amd64',TraceCount=3),At=at,Uptime=1412100,Live=dict(cpu=12.8,mem=41.6,disk=23.5,tx=2516582,rx=876544),Probes=probes)
                    req=Request(base+'/api/report',data=json.dumps(payload).encode(),headers={'X-Node':quote(node),'Authorization':'Bearer '+key,'Content-Type':'application/json'})
                    assert http.open(req).status==204
                report(now,latest)
                obj=page.request.get(base+'/api/overview?node='+quote(node)).json()
                count=obj['Usage']['Expected']
                with sqlite3.connect(Path(work,'vpslens.db')) as db:
                    def generate():
                        for j in range(max(1440,count)):
                            t=end-j*60
                            if j<count:
                                for k,v in [('txBytes',218e9),('rxBytes',108e9)]:
                                    yield node,k,60,t,v/max(1,count),1,1
                            if j>=1440:continue
                            for i,(k,v) in enumerate([('cpu',12.8),('mem',41.6),('disk',23.5),*latest.items()]):
                                a=j/15+i*13
                                q=.25*math.sin(a*.4)+.18*math.cos(a*.81)+.35*math.cos(a*2.75)+1.3*(math.cos(a*.15)**18)
                                val=max(0,v+q*[5,1,.1,12,6,14,.06][i])
                                yield node,k,60,t,val,1,1
                    db.executemany('insert or ignore into samples values(?,?,?,?,?,?,?)',generate())
                    for idx,label in enumerate(['示例电信','示例联通','示例移动']):
                        route=dict(Label=label,At=end,Family='IPv4',Path=['电信 CN2','联通 9929','移动 CMIN2'][idx],Confidence='较高',Reached=True,Hops=[])
                        if idx==0:route['Alternate']='icmp-reached'
                        db.execute('insert or replace into traces values(?,?,?,?,?)',(node,label,end,route['Path'],json.dumps(route)))
                page.reload()
                page.wait_for_selector('.hostcard')
                page.wait_for_timeout(350)
                page.screenshot(path='screenshots/04_多机总览_模拟数据.png',full_page=True)
                page.locator('.hostcard',has_text=node).click()
                page.locator('h1 select').select_option(label=node)
                page.wait_for_selector('.probe .spark')
                assert page.locator('.probe .spark').count()==3 and page.locator('.probe',has_text='TCP').count()==1
                assert '158.1 ms' in page.locator('.probe').first.inner_text()
                for width in [320,375,430,390]:
                    page.set_viewport_size({'width':width,'height':844})
                    page.wait_for_timeout(80)
                    assert page.evaluate('document.documentElement.scrollWidth<=window.innerWidth')
                # Use the simulated agent alone for the single-server mobile preview.
                page.route('**/api/live',lambda route:route.fulfill(json=[n for n in route.fetch().json() if n["Name"]==node]))
                page.reload()
                page.wait_for_selector('.probe .spark')
                page.wait_for_selector('.routes details')
                assert page.locator('.bottom').count()==0
                page.screenshot(path='screenshots/01_首页_模拟数据.png',full_page=True)
                route_card=page.locator('.routes')
                assert '21:00' in route_card.inner_text()
                traced=route_card.locator('details').filter(has=page.locator('p',has_text='ICMP 补测')).first
                traced.locator('summary').click()
                assert 'UDP 未确认终点' in traced.inner_text()
                for period in ('7 天','30 天'):
                    traced.get_by_role('button',name=period,exact=True).click()
                    traced.locator('.smallrow',has_text='ICMP').first.wait_for()
                traced.locator('summary').click()
                page.locator('.probe').first.click()
                page.wait_for_selector('.plot')
                assert page.locator('nav .chosen').inner_text()=='24 小时'
                assert '1440 次' in page.locator('dialog').inner_text()
                page.screenshot(path='screenshots/02_探测详情_模拟数据.png')
                for label in ['1 小时','7 天','30 天','1 年','24 小时']:
                    page.locator('nav button',has_text=label).click()
                    page.wait_for_selector('dialog .split')
                page.get_by_text('完成').click()
                page.wait_for_timeout(80)
                page.locator('.metrics button').first.click()
                page.wait_for_selector('.plot')
                assert 'CPU趋势' in page.locator('dialog').inner_text()
                page.get_by_text('完成').click()
                page.wait_for_timeout(80)
                page.locator('.flow button').click()
                page.wait_for_selector('dialog .text')
                assert '套餐额度' in page.locator('dialog').inner_text()
                page.get_by_text('完成').click()
                page.wait_for_timeout(80)
                page.locator('header button[aria-label=显示设置]').click()
                page.locator('dialog select').select_option('dark')
                page.get_by_text('完成').click()
                page.wait_for_timeout(100)
                with sqlite3.connect(Path(work,'vpslens.db')) as db:
                    db.execute("update samples set valid=0,total=0 where node=? and series=? and span=60 and stamp>=?",(node,targets[1],end-120))
                latest[targets[1]]=None
                report(max(now+1,int(time.time())),latest)
                page.reload()
                page.wait_for_selector('aside')
                assert '连续 3 次连接失败' in page.locator('aside').inner_text()
                page.screenshot(path='screenshots/03_异常深色_模拟数据.png',full_page=True)
                page.unroute('**/api/live')
                page.reload()
                page.locator('.hostcard',has_text='开发测试').click()
                page.wait_for_timeout(150)
                assert '示例' not in page.locator('body').inner_text()
                page.locator('.bottom button',has_text='对比').click()
                page.wait_for_selector('.comprow')
                page.locator('.compare input').check()
                page.locator('.bottom button',has_text='测速').click()
                page.locator('.speedpanel .primary').click()
                page.wait_for_selector('.speedpanel .record')
                page.locator('button',has_text='标准测速').click()
                page.locator('.speedpanel .primary').click()
                page.get_by_text('确认使用流量并开始').click()
                page.locator(".speedpanel .record").nth(1).wait_for(timeout=12000)
                out=page.request.get(base+'/api/speeds').json()[0]
                assert out['Up']>0 and out['Down']>0 and out['Latency']>0,out
                page.locator('button',has_text='深度测速').click()
                page.locator('.speedpanel .primary').click()
                assert '30 MiB' in page.locator('.speedpanel').inner_text()
                page.get_by_text('确认使用流量并开始').click()
                page.locator('.speedpanel .record').nth(2).wait_for(timeout=25000)
                deep=page.request.get(base+'/api/speeds').json()[0]
                assert deep['Attempts']==12 and deep['Up']>0 and deep['Loaded']>0,deep
                page.locator('.bottom button',has_text='总览').click()
                page.locator('.hostcard',has_text='开发测试').click()
                page.locator('.flow button').click()
                # Some test environments expose only loopback. A missing counter must
                # reject a calibration instead of silently creating a bogus baseline.
                for reading in ('17.25','0'):
                    page.locator('form.cal input').fill(reading)
                    with page.expect_response(lambda r:'/api/calibrate?' in r.url) as resp:
                        page.locator('form.cal .primary').click()
                    assert resp.value.request.post_data_json['GB']==float(reading)
                    local=page.request.get(base+'/api/live').json()[0]
                    if resp.value.status==409:
                        assert local['Live'].get('tx') is None or local['Live'].get('rx') is None
                        assert not local['Usage'].get('Calibration')
                        errors[:]=[e for e in errors if '409' not in e]
                        page.locator('.cal',has_text='校准失败').wait_for()
                    else:
                        assert resp.value.status==204
                        assert local['Usage']['Calibration']['Bytes']==float(reading)*1e9
                        page.get_by_text('恢复网卡统计').click()
                        page.get_by_text('已清除校准值').wait_for()
                        assert not page.request.get(base+'/api/live').json()[0]['Usage'].get('Calibration')
                page.get_by_text('完成').click()
                print('PASS decimal and zero calibration input, validated against interface availability')
                # A reverse proxy sends the web shell on the primary measurement path.
                page.route(base+'/measure?*',lambda route:route.fulfill(status=200,content_type='text/html',body='<html/>'))
                def home_run(button):
                    with page.expect_response(lambda r:r.url==base+'/api/speeds' and r.request.method=='POST',timeout=15000) as resp:
                        button.click()
                    assert resp.value.status==204
                    page.locator('.local .start',has_text='开始测速').wait_for()
                    return page.request.get(base+'/api/speeds').json()[0]
                home=home_run(page.locator('.local .start'))
                assert home['Up']>0 and home['Down']>0 and home['Mode']=='standard',home
                page.route(base+'/api/measure?*upload=1048576',lambda route:route.fulfill(status=413))
                limited=home_run(page.locator('.local .start'))
                assert limited['Down']>0 and limited['Failure']=='up/413' and limited['Up'] is None,limited
                assert '413' in page.locator('.local .bad').inner_text()
                errors[:]=[e for e in errors if '413' not in e]
                retried=home_run(page.locator('.local button',has_text='仅重试上传'))
                assert retried['Up']>0 and retried['Down'] is None and not retried.get('Failure'),retried
                page.locator('.local',has_text='上次下载').wait_for()
                page.route(base+'/api/measure?*',lambda route:route.fulfill(status=404))
                blocked=home_run(page.locator('.local .start'))
                assert blocked['Failure']=='ping/404' and blocked['Down'] is None,blocked
                errors[:]=[e for e in errors if '404' not in e]
                print('PASS homepage throughput, proxy fallback, HTTP 413 partial success, smaller upload retry, HTTP 404')
                page.locator('.bottom button',has_text='设置').click()
                page.get_by_text('退出登录').click()
                page.wait_for_selector('.access')
                assert page.request.get(base+'/api/live').status==401
                assert not errors,errors
                browser.close()
                print('PASS Chromium: real local TCP success/failure, 24h overview & default detail, 1440 simulated probes, five time ranges, usage, CPU, dark theme, 3 failures, node isolation, widths 320/375/390/430, compare, quick/standard/deep loopback transfers, logout')
        finally:
            proc.terminate();proc.wait(5)
if __name__=='__main__':test()
