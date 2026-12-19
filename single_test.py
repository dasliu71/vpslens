"""One real minute of loopback-only single-node sampling plus a restart."""
import json, os, sqlite3, subprocess, tempfile, time, socket
from pathlib import Path
from urllib.request import build_opener, ProxyHandler, HTTPCookieProcessor, Request
from urllib.error import HTTPError
from http.cookiejar import CookieJar

def run():
    exe=str(Path("vpslens").resolve())
    client=build_opener(ProxyHandler({}),HTTPCookieProcessor(CookieJar()))
    with tempfile.TemporaryDirectory() as tmp:
        with socket.socket() as port:
            port.bind(('127.0.0.1',0))
            num=port.getsockname()[1]
        base=f'http://127.0.0.1:{num}/api/'
        def get():
            return json.load(client.open(base+'live',timeout=5))
        for i in range(2):
            proc=subprocess.Popen([exe,'-port',str(num)],cwd=tmp)
            try:
                for _ in range(100):
                    time.sleep(.05)
                    try:
                        state=get()
                        if state[0]['At']:break
                    except HTTPError as e:
                        assert e.code==401 and not i
                        key=Path(tmp,'vpslens.db.key').read_text().strip()
                        client.open(Request(base+'login',data=json.dumps({'Key':key,'Remember':True}).encode(),headers={'X-VPSLens':'1'}),timeout=4).close()
                    except OSError:pass
                else:raise AssertionError("startup/session failure")
                assert len(state)==1 and state[0]['Name']=='Local'
                assert not state[0]['Probes']
                if not i:
                    time.sleep(64)
                    record=get()[0]
                    assert record['At']-state[0]['At']>=55 and record['Checked']==0
                    with sqlite3.connect(Path(tmp,'vpslens.db')) as db:
                        assert db.execute("select count(*) from samples where series='mem' and span=60").fetchone()[0]>=1
                        assert db.execute("pragma integrity_check").fetchone()==('ok',)
                    print("Single-host local smoke: 64 s, minute stored, database integrity OK")
                    print(*(x.strip() for x in Path('/proc',str(proc.pid),'status').read_text().splitlines() if x.startswith(('VmRSS:','VmHWM:'))))
                else:
                    print("PASS default Local, one node, remembered session after restart")
            finally:
                proc.terminate()
                assert proc.wait(6)==0
if __name__=='__main__':run()
