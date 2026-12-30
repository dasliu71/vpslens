"""Exercise compiled UI, authenticated Hub, and isolated synthetic Agent peers.

The peers advertise readiness but never claim a lease. No target is contacted.
"""
import json
import os
import re
from pathlib import Path
import secrets
import sqlite3
import socket
import subprocess
import tempfile
import time
from urllib.error import URLError
from urllib.request import build_opener, ProxyHandler, Request

from playwright.sync_api import sync_playwright

root_binary = Path(os.environ.get("VPSLENS_BINARY", "vpslens")).resolve()
with tempfile.TemporaryDirectory() as work, sync_playwright() as p:
    with socket.socket() as listener:
        listener.bind(("127.0.0.1", 0))
        port = listener.getsockname()[1]
    # Each fixture peer has its own ephemeral credential.
    peers = ("fixture-ready", "fixture-unready")
    keys = {node: secrets.token_hex(32) for node in peers}
    config = dict(Name="fixture-hub", Agents=keys, HealthCatalog={
        "Version": "browser-fixture", "Targets": [
            dict(ID="fixture", Alias="fixture-target", Province="JX", Carrier="telecom",
                 Address="59.43.1.1", Protocol="tcp", Family="IPv4", Port=443,
                 Source="synthetic", VerifiedAt="2026-01-01T00:00:00Z")
        ]})
    Path(work, "config.json").write_text(json.dumps(config))
    proc = subprocess.Popen([str(root_binary), "-config", "config.json", "-port", str(port)],
                            cwd=work, stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL)
    browser = None
    try:
        base = f"http://127.0.0.1:{port}"
        http = build_opener(ProxyHandler({}))
        def send(path, node, data):
            headers = {"X-Node": node, "Authorization": "Bearer "+keys[node], "Content-Type": "application/json"}
            with http.open(Request(base + path, json.dumps(data).encode(), headers), timeout=2) as response:
                return response.status
        for _ in range(100):
            try:
                assert send("/api/health-agent", peers[0], {"Version": 1}) == 204
                break
            except (OSError, URLError):
                if proc.poll() is not None:
                    raise
                time.sleep(.05)
        else:
            raise AssertionError("Health agent endpoint not reachable")
        for node in peers:
            assert send("/api/report", node, {"At": int(time.time()), "Live": {"cpu": 10}, "Info": {"Cores": 1}}) == 204
        browser = p.chromium.launch(executable_path=os.environ.get("CHROMIUM"), args=["--no-sandbox", "--no-proxy-server"])
        page = browser.new_page(locale="zh-CN")
        page.set_default_timeout(7000)
        page.goto(base)
        page.locator("input[type=password]").fill(Path(work, "vpslens.db.key").read_text().strip())
        page.locator("form button").click()
        page.locator(".server", has_text=peers[0]).locator("button.node").click()
        page.get_by_role("button", name=re.compile(r"^(网络体检 · 查看报告或选择项目|更多体检项目与专项报告) ›$")).click()
        page.get_by_role("button", name="选择体检项目").click()
        page.get_by_label(peers[1], exact=True).check()
        requests = []
        page.on("request", lambda r: requests.append(r.post_data_json) if "/api/health?" in r.url and r.method=="POST" else None)
        with page.expect_response(lambda r: "/api/health?node="+peers[0] == r.url.removeprefix(base) and r.request.method=="POST") as started:
            page.get_by_role("button", name="开始体检").dblclick()
        assert started.value.status == 200, started.value.status
        run = started.value.json()
        assert run["Batch"]
        page.get_by_role("alert").get_by_text(peers[1], exact=False).wait_for()
        assert len(requests)==2 and all("RetryOf" not in x for x in requests)
        assert len({x["Batch"] for x in requests})==1
        failed_url=base+"/api/health?node="+peers[1]
        with page.expect_response(lambda r: r.url==failed_url and r.request.method=="POST") as retried:
            page.get_by_role("button", name="仅重试未启动节点").click()
        assert retried.value.status==409
        assert len(requests)==3 and requests[2]["Batch"]==run["Batch"]
        assert requests[2]["Token"] in {x["Token"] for x in requests[:2]}
        page.reload()
        page.get_by_role("heading", name="专项体检").wait_for()
        page.get_by_role("button", name="停止并保留").click()
        page.get_by_role("button", name="删除报告").click()
        page.get_by_role("button", name="确认删除").click()
        page.get_by_role("button", name="选择体检项目").click()
        page.get_by_role("button", name="开始体检").wait_for()
        assert requests[-2:] == [{"Action":"cancel","ID":run["ID"]},{"Action":"delete","ID":run["ID"]}]
        assert page.request.get(base+"/api/health?node="+peers[0]).json()==[]
        # Populate deterministic reports only in the temporary fixture database.
        # The compiled page still reads them through the real authenticated API.
        now = int(time.time())
        def row(id, count, ms):
            return dict(ID=id, Province="JX", Carrier="telecom", Protocol="tcp", Family="IPv4",
                        Attempts=[dict(MS=ms, Failure="") for _ in range(count)], Median=ms, Status="success")
        def fixture(id, at, count, ms, state):
            return dict(ID=id, Mode="national", Protocol="tcp", Family="IPv4", State=state, Started=at,
                        Ended=at+1, Configured=1, TargetSet="fixture-choice", Network={},
                        Coverage=[dict(Province="JX",Carrier="telecom")], Results=[row("fixture",count,ms)])
        with sqlite3.connect(Path(work,"vpslens.db")) as db:
            for i,(id,count,ms,state) in enumerate([("original",5,9,"complete"),("partial",3,3,"cancelled"),("latest",5,6,"complete")]):
                at=now-12+i*3
                db.execute("INSERT INTO health_runs VALUES(?,?,?,?,?)",(peers[0],id,at,id,json.dumps(fixture(id,at,count,ms,state))))
            db.execute("INSERT INTO health_runs VALUES(?,?,?,?,?)",("fixture-hub","local",now,"local",json.dumps(fixture("local",now,3,3,"cancelled"))))
            db.execute("INSERT INTO health_cooldown VALUES(?,?)",("fixture-hub",now))
        page.reload()
        history=page.get_by_label("历史报告")
        history.select_option("partial")
        cell=page.locator("tbody button").first
        cell.wait_for()
        page.get_by_label("对比报告").select_option("original")
        assert "-6.0 ms" not in cell.inner_text()
        cell.click()
        assert page.locator(".health section[aria-live] h3").first.is_visible()
        assert "已取消" in page.locator(".health-report").inner_text()
        page.get_by_role("button",name="导出脱敏 JSON").click()
        preview=page.get_by_label("脱敏预览")
        snapshot=preview.input_value()
        assert json.loads(snapshot)["Results"][0]["Median"]==3
        page.get_by_role("button",name="删除报告").click()
        for _ in range(2):
            with page.expect_response(lambda r:r.url.endswith("/api/health?node="+peers[0]) and r.request.method=="GET",timeout=7000) as refreshed:
                page.evaluate("document.dispatchEvent(new Event('visibilitychange'))")
            # Response headers arrive before JSON consumption clears the in-flight guard.
            response=refreshed.value
            assert response.ok and isinstance(response.json(), list)
            page.wait_for_load_state("networkidle")
            page.evaluate("() => new Promise(done => requestAnimationFrame(() => requestAnimationFrame(() => done(true))))")
        assert preview.input_value()==snapshot
        assert page.get_by_role("button",name="确认删除").is_visible()
        assert page.get_by_role("button",name="关闭详情").is_visible()
        with page.expect_download() as exported:
            page.get_by_role("button",name="下载预览内容").click()
        assert Path(exported.value.path()).read_text()==snapshot
        history.select_option("latest")
        assert preview.count()==0
        assert page.get_by_role("button",name="确认删除").count()==0
        assert page.get_by_role("button",name="关闭详情").count()==0
        assert "-3.0 ms" in cell.inner_text()
        # Pause the actual start through the normal cooldown. Only the catalog
        # presentation is augmented; no synthetic return target is contacted.
        def add_form_fields(route):
            current=route.fetch().json()
            current["ReturnTargets"]=[dict(ID="synthetic-return",Family="IPv4")]
            route.fulfill(json=current)
        page.route("**/api/health?node=fixture-hub&catalog=1",add_form_fields)
        page.get_by_role("button",name="‹ 返回").click()
        page.locator("h1 select").select_option(label="fixture-hub")
        page.get_by_role("button", name=re.compile(r"^(网络体检 · 查看报告或选择项目|更多体检项目与专项报告) ›$")).click()
        page.get_by_role("button", name="选择体检项目").click()
        page.get_by_label("回程路径").select_option("deep")
        page.get_by_label("synthetic-return").check()
        with page.expect_response(lambda r:r.url.endswith("/api/health?node=fixture-hub") and r.request.method=="POST") as retry:
            page.get_by_role("button",name="只重测失败项").click()
        assert set(retry.value.request.post_data_json)=={"Action","Token","RetryOf"}
        assert retry.value.status==429
        print("compiled health UI: batch; polling preserves details, preview and deletion; switching clears them; partial excluded from delta; retry body minimal")

    finally:
        if browser:
            browser.close()
        proc.terminate()
        assert proc.wait(8)==0
