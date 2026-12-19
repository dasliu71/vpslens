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
        assert page.locator('.probe').count()==4
        assert page.locator('.local button').is_disabled()
        for w in [320,390,430,1024,390]:
            page.set_viewport_size({'width':w,'height':844})
            assert page.evaluate('document.documentElement.scrollWidth<=window.innerWidth')
        if '--screenshots' in sys.argv:
            page.screenshot(path='docs/'+lang[:2]+'.png',full_page=True)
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
            page.screenshot(path='docs/'+lang[:2]+'-dark.png',full_page=True)
        assert not errors,errors
        page.close()
        print('PASS offline, no remote requests, history and themes ·',lang)
    browser.close()
