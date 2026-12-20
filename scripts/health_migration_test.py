"""Run old -> candidate -> old against isolated synthetic SQLite state."""
import argparse
import json
import os
import shutil
import socket
import sqlite3
import subprocess
import tempfile
import time
from pathlib import Path
from urllib.error import HTTPError, URLError
from urllib.request import ProxyHandler, Request, build_opener

p = argparse.ArgumentParser()
p.add_argument("old", type=Path)
p.add_argument("candidate", type=Path)
args = p.parse_args()
old, candidate = (x.resolve() for x in (args.old, args.candidate))
client = build_opener(ProxyHandler({}))

with tempfile.TemporaryDirectory() as root:
    work = Path(root) / "state"
    work.mkdir()
    dbpath = work / "vpslens.db"
    keypath = work / "vpslens.db.key"
    config = work / "config.json"
    config.write_text(json.dumps({"Name": "Local", "Plans": {}, "Targets": {}, "Returns": {}}))
    with socket.socket() as sock:
        sock.bind(("127.0.0.1", 0))
        port = sock.getsockname()[1]
    def start(binary):
        proc = subprocess.Popen([str(binary), "-port", str(port), "-config", str(config)], cwd=work,
                                stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL)
        base = f"http://127.0.0.1:{port}/api/"
        try:
            for _ in range(100):
                if proc.poll() is not None:
                    raise RuntimeError("binary stopped early")
                try:
                    client.open(base + "live", timeout=0.5)
                except HTTPError as e:
                    assert e.code == 401 and keypath.is_file()
                    with client.open(Request(base + "login", json.dumps({"Key":keypath.read_text().strip()}).encode(),
                                             headers={"X-VPSLens":"1"}), timeout=1) as r:
                        assert r.status == 204
                        cookie=r.headers["Set-Cookie"].split(";",1)[0]
                    with client.open(Request(base + "live",headers={"Cookie":cookie}),timeout=1) as r:
                        assert json.load(r)[0]["Name"] == "Local"
                    return proc
                except (URLError, OSError):
                    time.sleep(0.05)
            raise RuntimeError("service did not start")
        except BaseException:
            proc.terminate()
            proc.wait(6)
            raise
    def stop(proc):
        proc.terminate()
        assert proc.wait(6)==0
    stop(start(old))
    old_key = keypath.read_bytes()
    old_mode = keypath.stat().st_mode & 0o777
    old_config = config.read_bytes()
    sample_stamp = int(time.time())//60*60 - 3600
    with sqlite3.connect(dbpath) as db:
        previous_schema = bool(db.execute("SELECT 1 FROM sqlite_master WHERE name='health_runs'").fetchone())
        db.execute("INSERT OR IGNORE INTO samples VALUES('Local','cpu',60,?,35,1,1)",(sample_stamp,))
    backup=Path(root)/"backup"
    shutil.copytree(work,backup,copy_function=shutil.copy2)
    def verify(has_health):
        assert keypath.read_bytes()==old_key and (keypath.stat().st_mode & 0o777)==old_mode
        assert config.read_bytes()==old_config
        with sqlite3.connect(dbpath) as db:
            assert db.execute("PRAGMA integrity_check").fetchone()==("ok",)
            assert db.execute("SELECT total FROM samples WHERE node='Local' AND series='cpu' AND span=60 AND stamp=?",(sample_stamp,)).fetchone()==(35.0,)
            assert bool(db.execute("SELECT 1 FROM sqlite_master WHERE name='health_runs'").fetchone())==has_health
    stop(start(candidate))
    verify(True)
    # Binary-only rollback can read the additive schema and original samples.
    stop(start(old))
    verify(True)
    shutil.rmtree(work)
    shutil.copytree(backup,work,copy_function=shutil.copy2)
    stop(start(old))
    verify(previous_schema)
    v0=subprocess.check_output([old,"version"],text=True).strip()
    v1=subprocess.check_output([candidate,"version"],text=True).strip()
    print(f"{v0} -> {v1} -> {v0}: credentials and configuration unchanged; sample and integrity verified; stopped backup restored.")
