"""Inline the read-only Vue demo, including its icon. No hosting needed."""
from pathlib import Path
from base64 import b64encode
import re
root=Path('web/demo-dist')
html=(root/'index.html').read_text().replace('<title>VPSLens</title>', '''<title>VPSLens · Interactive demo · 交互演示</title>
    <meta name="description" content="Explore server health, peak-hour comparisons, return routes, traffic forecasts and browser speed results with three simulated VPSs.">''')
icon='data:image/svg+xml;base64,'+b64encode((root/'icon.svg').read_bytes()).decode()
html=re.sub('<link rel="manifest"[^>]+>','',html)
html=re.sub(r'<script type="module"[^>]+></script>','',html)
style=next(root.glob('assets/*.css')).read_text()
html=re.sub('<link rel="stylesheet"[^>]*>',lambda m:'<style>'+style+'</style>',html)
js=next(root.glob('assets/*.js')).read_text()
html=html.replace('</body>','<script type="module">'+js.replace('</script','<\\/script')+'</script></body>').replace('/icon.svg',icon)
html=html.replace('<head>',"""<head><meta http-equiv="Content-Security-Policy" content="default-src 'none'; img-src data:; style-src 'unsafe-inline'; script-src 'unsafe-inline'; connect-src 'none'">""")
Path('out').mkdir(exist_ok=True)
Path('out/VPSLens-demo.html').write_text(html)
