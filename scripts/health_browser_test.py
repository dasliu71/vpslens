"""Exercise compiled UI, authenticated Hub, and isolated synthetic Agent peers.

The peers advertise readiness but never claim a lease. No target is contacted.
"""
import json
import os
from pathlib import Path
import secrets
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
        page.locator(".hostcard", has_text=peers[0]).click()
        page.get_by_role("button", name="网络体检 · 查看报告或选择项目 ›").click()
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
        page.get_by_role("heading", name="网络体检").wait_for()
        page.get_by_role("button", name="停止并保留").click()
        page.get_by_role("button", name="删除报告").click()
        page.get_by_role("button", name="确认删除").click()
        page.get_by_role("button", name="开始体检").wait_for()
        assert requests[-2:] == [{"Action":"cancel","ID":run["ID"]},{"Action":"delete","ID":run["ID"]}]
        assert page.request.get(base+"/api/health?node="+peers[0]).json()==[]
        print("compiled health UI: batch success/failure, duplicate click, reload, remote cancel/delete")
    finally:
        if browser:
            browser.close()
        proc.terminate()
        assert proc.wait(8)==0
