"""Isolated browser acceptance for the full-check UI.

Requires a freshly built VPSLens binary and Chromium. Network evidence is
synthetic; no WAN targets are contacted.
"""
import argparse, json, pathlib, socket, subprocess, tempfile, time
from playwright.sync_api import sync_playwright
from urllib.parse import urlparse, parse_qs
args=argparse.ArgumentParser(description=__doc__)
args.add_argument('--binary', default='./vpslens', type=pathlib.Path)
args.add_argument('--chromium', default=None)
args.add_argument('--screenshots', type=pathlib.Path, default=None)
options=args.parse_args()
binary=options.binary.resolve()
with socket.socket() as listener:
    listener.bind(("127.0.0.1",0))
    port=listener.getsockname()[1]
host=f"http://127.0.0.1:{port}"
with tempfile.TemporaryDirectory() as tmp:
    root=pathlib.Path(tmp)
    (root/"test.json").write_text(json.dumps({"Name":"Fixture standalone","HealthServices":{},"Targets":{}}))
    process=subprocess.Popen([str(binary),"-config","test.json","-port",str(port)],cwd=tmp,stdout=subprocess.DEVNULL,stderr=subprocess.PIPE)
    try:
        key=root/"vpslens.db.key"
        for _ in range(100):
            if key.exists():break
            if process.poll() is not None: raise RuntimeError(process.stderr.read().decode())
            time.sleep(.05)
        with sync_playwright() as playwright:
            browser=playwright.chromium.launch(executable_path=options.chromium,args=["--no-sandbox","--disable-gpu","--no-proxy-server"])
            page=browser.new_page(viewport={"width":390,"height":844},locale="zh-CN",is_mobile=True,has_touch=True,accept_downloads=True)
            page.set_default_timeout(5000)
            run=None
            errors=[]
            page.on("pageerror",lambda e: errors.append(str(e)))
            def intercept(route):
                global run
                if route.request.method=="GET":
                    if "history=1" in route.request.url:
                        route.fulfill(json=[{"ID":run["ID"],"Started":run["Started"],"Ended":run["Ended"],"State":"cancelled"}])
                        return
                    data={"Ready":True,"InterfaceCeiling":64*1024*1024,**({"Run":run} if run else {})}
                    if "report=1" in route.request.url:
                        data["Comparison"]={"Available":False,"Reason":"current-incomplete"}
                        data["Evidence"]=[
                            {"Stage":1,"Slot":"local","Local":{"MTU":1500}},
                            {"Stage":2,"Slot":"JX/telecom","Latency":{"Province":"JX","Carrier":"telecom","Stats":{"Median":154.45,"P95":215.8,"Valid":19,"Attempts":20}}},
                            {"Stage":3,"Slot":"JX/telecom/tcp","Route":{"Province":"JX","Carrier":"telecom","Protocol":"tcp","Status":"reached","Reached":True,"Visible":12,"AS":[4134,4809,4837,9808,58453,58807,23911,13335,1239,3356],"Hops":[{"TTL":1,"AS":4134,"RTTMS":3.5}],"Access":"163","Backbone":"CN2 clues","Quality":{"Transit":"AS4134","Raw":"CN2GIA","Line":"CN2GT","EntryTTL":2,"EntryAS":4809,"Approximate":False}}},
                            {"Stage":3,"Slot":"JX/telecom/udp","Route":{"Province":"JX","Carrier":"telecom","Protocol":"udp","Status":"unconfirmed","Reached":False,"Visible":1,"Hops":[{"TTL":1,"AS":4134}]}},
                        ]
                        rows=data["Evidence"]
                        for pi,province in enumerate(("BJ","SH","JX","GD","ZJ","SC")):
                            for ci,carrier in enumerate(("telecom","unicom","mobile")):
                                if (province,carrier) in (("JX","telecom"),("GD","mobile")): continue
                                rows.append({"Stage":2,"Slot":f"{province}/{carrier}","Latency":{"Province":province,"Carrier":carrier,"Stats":{"Median":130+pi*5+ci*1.7,"Valid":18,"Attempts":20}}})
                        def route_row(p,c,proto,status,raw="",conflict=False):
                            r={"Province":p,"Carrier":c,"Protocol":proto,"Status":status,"Reached":status in ("reached","endpoint-only"),
                                "Visible":0 if status=="not-run" else 4,"ConflictingEvidence":conflict}
                            if raw: r["Quality"]={"Transit":"AS1299","Raw":raw,"Line":raw}
                            return {"Stage":3,"Slot":f"{p}/{c}/{proto}","Route":r}
                        rows.extend([route_row("BJ","telecom","tcp","reached","CN2GIA"),route_row("BJ","telecom","udp","unconfirmed","163"),
                                     route_row("SH","unicom","tcp","unconfirmed","163",True),route_row("SH","unicom","udp","endpoint-only","CMI"),
                                     route_row("GD","mobile","tcp","not-run"),route_row("SC","telecom","tcp","reached","4837")])
                    route.fulfill(json=data)
                    return
                payload=route.request.post_data_json
                if payload["Action"]=="start":
                    assert payload["Confirm"] is True and set(payload)=={"Action","ID","Confirm"}
                    run={"ID":payload["ID"],"Started":int(time.time()),"Updated":int(time.time()),"Ended":0,"Stage":2,"Done":5,"Total":18,"Bytes":2000000,"State":"running"}
                    route.fulfill(json=run)
                else:
                    assert payload["Action"]=="cancel" and payload["ID"]==run["ID"]
                    run["State"]="cancelled"
                    route.fulfill(status=202)
            def fake_live(route):
                route.fulfill(json=[dict(Name=n,Online=True,FullMode=m,Info={},Probes={},Live={},At=int(time.time())) for n,m in [('Example Hub','hub'),('Example West','remote')]])
            page.route("**/api/live",fake_live)
            page.route(lambda u: urlparse(u).path=="/api/remote-full" and parse_qs(urlparse(u).query).get("node")==["Example West"],intercept)
            page.route("**/api/health/full*",lambda route:route.fulfill(status=404))
            page.goto(host)
            page.locator("input[type=password]").fill(key.read_text().strip())
            page.locator("form button").click()
            page.get_by_role("button",name="Example West · 网络体检").click(timeout=4500)
            card=page.locator(".health-full")
            card.get_by_role("button",name="开始完整体检").wait_for()
            for width in [320,375,390,430]:
                page.set_viewport_size({"width":width,"height":844})
                assert card.evaluate("(el) => el.scrollWidth <= el.clientWidth"), width
                assert not page.get_by_text("网络体检 · 查看报告或选择项目").count(), width
            card.get_by_role("button",name="开始完整体检").click()
            assert page.get_by_text("本次双向预算", exact=False).count() == 0
            assert page.get_by_role("button",name="返回",exact=True).evaluate("(el)=>el===document.activeElement")
            page.get_by_role("button",name="确认开始").click()
            card.get_by_text("重点延迟 · 5/18").wait_for()
            page.reload()
            card.get_by_text("重点延迟 · 5/18").wait_for()
            card.get_by_role("button",name="停止本次体检").click()
            stop=page.get_by_role("dialog",name="停止本次体检？")
            stop.get_by_role("button",name="继续体检").wait_for()
            assert stop.get_by_role("button",name="继续体检").evaluate("(el)=>el===document.activeElement")
            stop.get_by_role("button",name="继续体检").click()
            assert run["State"]=="running"
            card.get_by_role("button",name="停止本次体检").click()
            stop.get_by_role("button",name="确认停止").click()
            card.get_by_text("已停止",exact=True).wait_for()
            if options.screenshots:
                options.screenshots.mkdir(parents=True,exist_ok=True)
                page.screenshot(path=options.screenshots/"手机首页.png",full_page=True)
            actions = card.locator(".health-full-actions").first
            for width in [320,375,390,430]:
                page.set_viewport_size({"width":width,"height":844})
                assert actions.locator("button").count() == 3
                assert actions.evaluate("""el => {
                    const controls = [...el.querySelectorAll('button')];
                    const buttons = controls.map(b => b.getBoundingClientRect());
                    const first = getComputedStyle(controls[0]);
                    if (!controls.every(b => {const css = getComputedStyle(b); return b.classList.contains('dashboard-card-action') &&
                      css.color === first.color && css.backgroundColor === first.backgroundColor && css.borderColor === first.borderColor;
                    })) return false;
                    return buttons.every((a,i) => a.height >= 44 && a.width >= 44 && a.top === buttons[0].top && buttons.slice(i+1).every(
                      b => a.right + 9 <= b.left));
                }"""), width
            if options.screenshots: run["State"]="complete"
            card.get_by_role("button",name="最新报告").click()
            latest=page.get_by_role("dialog",name="网络体检")
            latest.wait_for()
            assert latest.get_by_role("heading").evaluate("(el)=>el===document.activeElement")
            matrix=latest.get_by_role("table")
            assert matrix.locator("tbody th").all_text_contents()==["北京","上海","江西","广东"]
            assert matrix.locator("thead th").all_text_contents()==["地区","电信","联通","移动"]
            assert latest.get_by_text("延迟采样 199/220",exact=True).count()==1
            assert latest.get_by_text("TCP 终点确认 2/3",exact=True).count()==1
            assert latest.get_by_text("UDP 终点确认 1/3",exact=True).count()==1
            assert matrix.locator("tbody tr").first.get_by_text("TCP CN2 GIA").count()==1
            assert matrix.locator("tbody tr").first.get_by_text("UDP 163").count()==1
            assert matrix.locator("tbody tr").nth(1).locator("td").nth(1).get_by_text("未确认").count()==1
            assert matrix.locator("tbody tr").last.locator("td").last.get_by_text("—",exact=True).count()==1
            assert not matrix.get_by_text("浙江",exact=False).count() and not matrix.get_by_text("四川",exact=False).count()
            for scheme in ("light","dark"):
                page.emulate_media(color_scheme=scheme)
                for width in [320,375,390,430,850,1440]:
                    page.set_viewport_size({"width":width,"height":900})
                    assert latest.evaluate("(e)=>e.scrollWidth<=e.clientWidth"), (scheme,width)
                    assert page.evaluate("document.documentElement.scrollWidth<=innerWidth"), (scheme,width)
                    assert matrix.evaluate("""e=>{
                        const head=[...e.tHead.rows[0].cells].map(x=>x.getBoundingClientRect().left);
                        return [...e.tBodies[0].rows].every(r=>[...r.cells].every((c,i)=>Math.abs(c.getBoundingClientRect().left-head[i]) < 0.5));
                    }"""), (scheme,width)
            if options.screenshots:
                page.emulate_media(color_scheme="light")
                page.set_viewport_size({"width":390,"height":844})
                latest.screenshot(path=options.screenshots/"VPSLens-最新报告-手机.png")
                page.set_viewport_size({"width":1440,"height":900})
                latest.screenshot(path=options.screenshots/"VPSLens-最新报告-电脑.png")
            latest.get_by_role("button",name="检测详情").click()
            card.get_by_text("三网回程",exact=True).click()
            card.get_by_text("已到达 · 12 可见跳").wait_for()
            card.get_by_text("算法推断 · AS4134 → CN2GIA").wait_for()
            card.get_by_text("此记录未保存线路判定").wait_for()
            assert not card.get_by_text("CN2GT", exact=False).count()
            card.get_by_text("查看脱敏逐跳证据").first.click()
            card.get_by_text("TTL 1 · AS4134 · 3.5 ms").wait_for()
            latest.get_by_role("button",name="历史对比",exact=True).click()
            card.get_by_text("本次未完成，不计算差值。").wait_for()
            latest.get_by_role("button",name="分享报告",exact=True).click()
            with page.expect_download() as downloaded:
                card.get_by_role("button",name="保存脱敏 JSON").click()
            file=json.loads(pathlib.Path(downloaded.value.path()).read_text())
            assert file["State"]==run["State"] and len(file["Evidence"])==26
            assert file["Evidence"][2]["Route"]["Quality"]["Raw"]=="CN2GIA"
            assert "Quality" not in file["Evidence"][3]["Route"]
            assert "ID" not in file and run["ID"] not in json.dumps(file)
            card.get_by_role("button",name="预览脱敏长图").click()
            page.get_by_text("只保存到本地，不会上传。").wait_for()
            with page.expect_download() as image:
                page.get_by_role("button",name="保存长图").click()
            assert pathlib.Path(image.value.path()).read_bytes().startswith(b'\x89PNG\r\n\x1a\n')
            page.get_by_role("button",name="关闭预览").click()
            latest.get_by_role("button",name="关闭",exact=True).click()
            assert not latest.is_visible()
            card.get_by_role("button",name="体检历史").click()
            card.get_by_text("只看北京时间 20–23 点").wait_for()
            card.get_by_role("button",name="近 30 天").click()
            assert card.get_by_role("button",name="近 30 天").get_attribute("aria-pressed")=="true"
            history_record=card.locator(".health-full-history li button").first
            history_record.wait_for()
            history_record.click()
            assert not latest.is_visible()
            card.get_by_text("三网回程",exact=True).wait_for()
            for scheme in ["light","dark"]:
                page.emulate_media(color_scheme=scheme)
                for width in [320,375,390,430]:
                    page.set_viewport_size({"width":width,"height":844})
                    assert card.evaluate("(el) => el.scrollWidth <= el.clientWidth"), (scheme,width)
                    assert page.evaluate("document.documentElement.scrollWidth <= innerWidth"), (scheme,width)
                    assert card.locator("button, summary, label.health-full-filter").evaluate_all("""els => els
                        .filter(el => el.getClientRects().length)
                        .every(el => {const b=el.getBoundingClientRect(); return b.height>=44 && b.width>=44})"""), (scheme,width)
            if options.screenshots:
                page.set_viewport_size({"width":390,"height":844})
                page.emulate_media(color_scheme="light")
                card.screenshot(path=options.screenshots/"体检报告与历史.png")
            old_id=run["ID"]
            card.get_by_role("button",name="开始体检").click()
            page.get_by_role("button",name="确认开始").click()
            card.get_by_text("重点延迟 · 5/18").wait_for()
            assert run["ID"] != old_id
            card.get_by_role("button",name="停止本次体检").click()
            stop.get_by_role("button",name="确认停止").click()
            card.get_by_text("已停止",exact=True).first.wait_for()
            assert not errors, errors
            print("PASS: synthetic full-check card at 320/375/390/430px, one confirmation, progress after reload, cancellation, and history, guarded comparison, redacted JSON and PNG preview in light/dark modes")
            browser.close()
    finally:
        process.terminate()
        try: process.wait(3)
        except subprocess.TimeoutExpired: process.kill(); process.wait()
