"""Offline synthetic 93-cell matrix; no production data or network requests."""
import os
from pathlib import Path
from playwright.sync_api import sync_playwright

with sync_playwright() as p:
    browser = p.chromium.launch(executable_path=os.getenv("CHROMIUM"))
    source = Path("out/VPSLens-demo.html").resolve().as_uri()
    for width in (320, 375, 390, 430, 1024):
        for scheme in ("light", "dark"):
            page = browser.new_page(viewport={"width": width, "height": 800}, color_scheme=scheme, locale="zh-CN", offline=True)
            external = []
            page.on("request", lambda r: external.append(r.url) if r.url.startswith(("http://", "https://")) else None)
            page.goto(source + "#single")
            card = page.locator(".health-full")
            card.get_by_text("模拟报告，不发起探测。").wait_for()
            assert not card.get_by_role("button", name="开始完整体检").count()
            card.get_by_role("button", name="最新报告").click()
            card.get_by_role("table",name="四地延迟与回程推断").wait_for()
            page.goto(source + "#health")
            page.get_by_role("heading", name="专项体检").wait_for()
            assert page.locator("tbody tr").count() == 31
            assert page.locator("tbody td").count() == 93
            assert page.get_by_text("仅为模拟数据，不发送探测。").is_visible()
            page.get_by_role("button",name="西南 +").click()
            assert page.get_by_text("云南",exact=True).is_visible()
            assert page.evaluate("document.documentElement.scrollWidth <= window.innerWidth")
            page.locator("tbody button").first.click()
            assert page.get_by_role("button", name="关闭详情").is_visible()
            page.get_by_role("button", name="‹ 返回").click()
            page.locator(".health-full").get_by_text("模拟报告，不发起探测。").wait_for()
            assert not external, external
            page.close()
    for width in (320, 375, 390, 430, 1024):
        page = browser.new_page(viewport={"width": width, "height": 800}, locale="en-US", offline=True)
        page.add_init_script("localStorage.setItem('vpslens.lang','en')")
        page.goto(source + "#single")
        card = page.locator(".health-full")
        card.get_by_role("button",name="Latest report").click()
        card.get_by_role("button",name="Share report",exact=True).click()
        assert card.evaluate("(el) => el.scrollWidth <= el.clientWidth"), width
        page.goto(source + "#health")
        page.get_by_role("heading", name="Additional checks").wait_for()
        assert page.locator("tbody td").count() == 93
        assert page.evaluate("document.documentElement.scrollWidth <= window.innerWidth")
        page.close()
    browser.close()
