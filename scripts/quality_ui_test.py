"""Synthetic UI acceptance; no real VPS, remote targets, or external APIs."""
import argparse, json, pathlib, socket, subprocess, tempfile, time
from playwright.sync_api import sync_playwright
p=argparse.ArgumentParser(description=__doc__)
p.add_argument('--binary',default='./vpslens')
p.add_argument('--chromium')
p.add_argument('--screenshots',type=pathlib.Path)
a=p.parse_args()
with socket.socket() as s:
    s.bind(('127.0.0.1',0));port=s.getsockname()[1]
with tempfile.TemporaryDirectory() as tmp:
    root=pathlib.Path(tmp);now=int(time.time())
    snapshot=root/'snapshot.json'
    snapshot.write_text(json.dumps(dict(schema=1,at=now,series=[
       dict(label='Lab A',region='Example East',carrier='Carrier A',family=4,kind='tcp',generation='fixture-a',summary=dict(planned=288,observed=260,success=250,failed=10,missing=28,p50=143.2,p95=188.1),history=[dict(at=now,status='ok',ms=144.3)]),
       dict(label='Lab A',region='Example East',carrier='Carrier A',family=6,kind='tcp',generation='fixture-b',summary=dict(planned=288,observed=2,success=0,failed=2,missing=286,p50=None,p95=None),history=[])],
       routes=[dict(label='Lab A',region='Example East',carrier='Carrier A',family=4,kind='route',generation='fixture-c',history=[dict(at=now,status='unconfirmed',hops=[dict(ttl=1,asn=64500,ms=3.1,loss=0)])])],
       host=[dict(at=now,steal=0.2,load=0.1)],external=[dict(at=now,family=4,kind='bgp',label='Example RIS',status='observed',summary='Synthetic AS64500',paths=[dict(path=[64501,64500],count=1)],observed_paths=1)])))
    (root/'fixture.json').write_text(json.dumps(dict(Name='Example Hub',Targets={},QualitySnapshot=str(snapshot))))
    proc=subprocess.Popen([str(pathlib.Path(a.binary).resolve()),'-config','fixture.json','-port',str(port)],cwd=root,stdout=subprocess.DEVNULL,stderr=subprocess.PIPE)
    try:
        key=root/'vpslens.db.key'
        for _ in range(100):
            if key.exists():break
            if proc.poll() is not None:raise RuntimeError(proc.stderr.read().decode())
            time.sleep(.1)
        with sync_playwright() as pw:
            b=pw.chromium.launch(executable_path=a.chromium,args=['--no-sandbox','--disable-gpu','--no-proxy-server'])
            page=b.new_page(viewport={'width':390,'height':844},locale='zh-CN')
            errors=[];page.on('pageerror',lambda e:errors.append(str(e)))
            page.goto(f'http://127.0.0.1:{port}')
            page.locator('input[type=password]').fill(key.read_text().strip())
            page.locator('form button').click()
            page.get_by_role('button',name='网络质量 · 证据工作台 ›').click(timeout=6000)
            card=page.locator('.quality-workbench')
            card.get_by_text('250 / 10 / 28',exact=False).wait_for()
            assert '260/288' in card.inner_text()
            for w in [320,375,390,430,1366]:
                page.set_viewport_size({'width':w,'height':900})
                assert card.evaluate('(e)=>e.scrollWidth<=e.clientWidth+1'),w
                if a.screenshots and w in (390,1366):
                    a.screenshots.mkdir(parents=True,exist_ok=True)
                    page.screenshot(path=a.screenshots/f'quality-{w}.png',full_page=True)
            card.get_by_role('button',name='回程证据').click()
            assert '终点未确认' in card.inner_text()
            card.get_by_role('button',name='去程 / BGP / IP').click()
            assert 'Synthetic AS64500' in card.inner_text()
            card.get_by_role('button',name='宿主机').click()
            assert 'Steal 0.2%' in card.inner_text()
            assert not errors,errors
            b.close()
    finally:
        proc.terminate();proc.wait(timeout=8)
print('PASS synthetic quality snapshot: auth, missing vs failed, route evidence, BGP, host, mobile/desktop')
