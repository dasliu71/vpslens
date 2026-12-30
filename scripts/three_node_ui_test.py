import json, time, sys, pathlib, threading, http.server
from urllib.parse import urlparse,parse_qs
from playwright.sync_api import sync_playwright
root=pathlib.Path(__file__).resolve().parents[1]/'web'/'dist'
class Handler(http.server.SimpleHTTPRequestHandler):
    def __init__(self,*args,**kw): super().__init__(*args,directory=str(root),**kw)
    def log_message(self,*args):pass
server=http.server.ThreadingHTTPServer(('127.0.0.1',0),Handler)
threading.Thread(target=server.serve_forever,daemon=True).start()
host=f'http://127.0.0.1:{server.server_port}'
now=int(time.time()); keys=['tcp/江西电信','tcp/江西联通','tcp/江西移动','tcp/本机 443']
names=['Example Hub','Example West','Example East']
def node(i):
    return dict(Name=names[i],Country=['US','US','JP'][i],Region=['洛杉矶','Oregon','日本东京'][i],Role=['主力','备用','备用'][i],Price=['US$10/月','Free','¥10/月'][i],Bandwidth=['1 Gbps','','500 Mbps'][i],Online=True,FullMode='hub' if i==0 else 'remote',At=now,Checked=now,Live=dict(cpu=10,mem=15,disk=8,rx=1234,tx=503),Probes=dict(zip(keys,[[144,138,141,.3],[185,245,221,None],[127,115,287,1.9]][i])),Info=dict(Targets={k:'synthetic-'+str(j) for j,k in enumerate(keys)},TraceCount=3),Usage=dict(Gap=False))
state={'nodes':[node(i) for i in range(3)]}
def api(r):
    path=urlparse(r.request.url); q=parse_qs(path.query); name=q.get('node',[''])[0]
    if path.path=='/api/live': data=state['nodes']
    elif path.path=='/api/overview': data={'Usage':dict(Limit=500e9,Used=300e6,ExpiryDays=29)}
    elif path.path=='/api/routes':
        data=[dict(Label=k.split('/')[1],Reached=True,Quality=dict(Line=['163','4837','CMI'][i]),Path=['163','4837','CMI'][i]) for i,k in enumerate(keys[:3])]
    elif path.path=='/api/compare':
        data=[dict(Node=n['Name'],N=1500 if i<2 else 3,Failed=0,Median=140+i,P95=150+i,Trend=[140+i]*48) for i,n in enumerate(state['nodes'])]
    elif path.path=='/api/events': data=[]
    elif path.path=='/api/health': data={}
    elif path.path.startswith('/api/health/full') or path.path=='/api/remote-full': data={'Ready':False}
    else: data={}
    r.fulfill(json=data)
with sync_playwright() as p:
    browser=p.chromium.launch(args=['--no-sandbox','--disable-gpu','--no-proxy-server'])
    screen=pathlib.Path('out/three-node-screens');screen.mkdir(parents=True,exist_ok=True)
    page=browser.new_page(viewport={'width':390,'height':844},locale='zh-CN')
    page.route('**/api/**',api); errors=[]; page.on('pageerror',lambda e:errors.append(str(e)))
    page.goto(host)
    page.locator('.servers .server').last.wait_for()
    for width in [320,375,390,430,840,1160,1366]:
        page.set_viewport_size({'width':width,'height':900})
        assert page.locator('.servers .server').count()==3
        assert '🇯🇵' in page.locator('.servers .server',has_text='Example East').inner_text()
        assert '🇺🇸' in page.locator('.servers .server',has_text='Example West').inner_text()
        assert page.locator('main').evaluate('(e)=>e.scrollWidth<=e.clientWidth+1'),width
        assert page.locator('.node-actions button').evaluate_all('(es)=>es.every(e=>e.getBoundingClientRect().height>=43.9)'),width
        if width>=1160:
            assert page.locator('.servers .server').evaluate_all('(es)=>es.every(e=>Math.abs(e.getBoundingClientRect().top-es[0].getBoundingClientRect().top)<1)'),width
        if width in (390,1366):page.screenshot(path=str(screen/f'fleet-{width}.png'))
    page.locator('.bottom button').nth(1).click()
    page.locator('.trio').wait_for()
    assert page.locator('.trio button.duelrow').count()==3
    assert page.locator('.trio .winner').count()==3
    for width in [320,375,390,430,1366]:
        page.set_viewport_size({'width':width,'height':900})
        assert page.locator('.trio').evaluate('(e)=>e.scrollWidth<=e.clientWidth+1'),width
        assert page.locator('main').evaluate('(e)=>e.scrollWidth<=e.clientWidth+1'),width
        if width in (390,1366):page.screenshot(path=str(screen/f'compare-{width}.png'))
    # one mismatched target must suppress the highlight for only that row.
    state['nodes'][2]['Info']['Targets'][keys[0]]='different'
    page.reload();page.locator('.bottom button').nth(1).click();page.locator('.trio').wait_for(); assert page.locator('.trio button.duelrow').first.locator('.winner').count()==0
    # With one fresh reporter, preserve all three labeled columns but show
    # stale/missing separately from a failed active probe and no winner.
    state['nodes'][1]['Online']=False
    state['nodes'][2]['Checked']=now-100
    page.reload();page.locator('.bottom button').nth(1).click();page.locator('.trio').wait_for()
    assert page.locator('.trio .winner').count()==0
    text=page.locator('.trio').inner_text()
    assert ('离线' in text or 'Offline' in text) and ('未采样' in text or 'No data' in text)
    state['nodes'][1]['Online']=True
    state['nodes'][2]['Checked']=now
    # leave original two-node comparison intact
    state['nodes']=state['nodes'][:2]
    page.reload();page.locator('.bottom button').nth(1).click();page.locator('.duel').wait_for();assert page.locator('.trio').count()==0
    assert page.locator('.duel .headings').inner_text().strip().endswith(('相差','Gap'))
    assert not errors,errors
    browser.close()
server.shutdown()
print('PASS 3-node mobile and desktop layout, two-node regression, incompatible target suppression')
