"""Exercise the offline demo without network and generate optional README images."""
import os,sys
from pathlib import Path
from playwright.sync_api import sync_playwright
with sync_playwright() as pw:
    browser=pw.chromium.launch(executable_path=os.getenv('CHROMIUM'))
    for lang in ['en-US','zh-CN']:
        page=browser.new_page(locale=lang,viewport={'width':390,'height':844},device_scale_factor=1,offline=True)
        errors=[]
        page.on("pageerror",lambda e:errors.append(str(e)))
        page.on('console',lambda msg:errors.append(msg.text) if msg.type=='error' else None)
        page.on('request',lambda r:errors.append(r.url[:80]) if r.url.startswith('http') else None)
        page.goto(Path('out/VPSLens-demo.html').resolve().as_uri())
        page.wait_for_timeout(450)
        assert not errors,errors
        page.set_default_timeout(4500)
        assert page.locator('.choices a').count()==6
        for scene in ['routes','traffic','speed','single','fleet','compare']:
            page.locator('.choices a[href="#'+scene+'"]').click()
            page.wait_for_selector('a[href="#guide"]')
            if scene=='routes':
                page.locator('.routes summary').nth(1).click()
                assert 'ICMP' in page.locator('details[open]').inner_text()
                assert '＊' in page.locator('details[open]').inner_text()
            if scene=='traffic':
                bar=page.locator('progress').first
                for index,style in [(0,'normal'),(1,'warn'),(2,'critical'),(1,'warn')]:
                    page.locator('.tabs button').nth(index).click()
                    assert style in (bar.get_attribute('class') or 'normal')
            if scene=='speed':
                assert all(x in page.locator('main').inner_text() for x in ['Aurora','Birch','Cedar'])
            for width in [320,390,1024,390]:
                page.set_viewport_size({'width':width,'height':844})
                assert page.evaluate('document.documentElement.scrollWidth<=window.innerWidth'),(scene,width)
            if scene=='compare': break
            if '--screenshots' in sys.argv and scene in ['routes','traffic','speed']:
                page.wait_for_timeout(180)
                page.screenshot(path='docs/'+lang[:2]+'-'+scene+'.png')
            page.locator('a[href="#guide"]').click()
            page.wait_for_selector('.choices')
        top=page.locator('.compare .comprow:not(.subhead)').first
        assert 'Birch' in top.inner_text()
        for w in [320,375,390,430,1024,390]:
            page.set_viewport_size({'width':w,'height':844})
            assert page.evaluate('document.documentElement.scrollWidth<=window.innerWidth'),w
        if '--screenshots' in sys.argv:
            page.screenshot(path='docs/'+lang[:2]+'-compare.png')
        page.locator('.compare input').click()
        page.wait_for_timeout(150)
        assert 'Aurora' in top.inner_text()
        for i in [2,0,1]:
            page.locator('.compare nav button').nth(i).click()
            assert 'Aurora' in top.inner_text()
            if i==2: assert '25920' in page.locator('.compare').inner_text()
        page.locator('.bottom button').first.click()
        page.wait_for_selector('.fleetgrid .hostcard')
        if '--screenshots' in sys.argv:
            page.screenshot(path='docs/'+lang[:2]+'-fleet.png')
        page.locator('.fleetgrid .hostcard button').first.click()
        page.wait_for_selector('.probe')
        assert page.locator('.probe').count()==4
        assert page.locator('.local button').is_disabled()
        for w in [320,390,430,1024,390]:
            page.set_viewport_size({'width':w,'height':844})
            assert page.evaluate('document.documentElement.scrollWidth<=window.innerWidth')
        if '--screenshots' in sys.argv:
            page.screenshot(path='docs/'+lang[:2]+'.png')
        page.locator('.probe').first.click()
        page.wait_for_selector('dialog .plot')
        assert ('24 h' if lang.startswith('en') else '24 小时') in page.locator('nav .chosen').inner_text()
        if '--screenshots' in sys.argv:
            page.screenshot(path='docs/'+lang[:2]+'-history.png')
        page.locator('.sheet-head button').click()
        page.wait_for_timeout(120)
        page.locator('header button').last.click()
        page.locator('dialog select').select_option('dark')
        page.locator('.sheet-head button').click()
        page.wait_for_timeout(160)
        if '--screenshots' in sys.argv:
            page.screenshot(path='docs/'+lang[:2]+'-dark.png')
        assert not errors,errors
        page.close()
        print('PASS offline, no remote requests, history and themes ·',lang)
    browser.close()

# Exercise the new isolated health view without changing the six existing scenes.
if __name__ == "__main__":
    import runpy
    runpy.run_path("scripts/health_demo_test.py")
