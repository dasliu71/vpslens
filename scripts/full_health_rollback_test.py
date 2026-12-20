"""Fixture-only rollback rehearsal using two real standalone binaries.

Pass the pinned base and candidate builds. There is deliberately no option
to pass in an existing database, production config, or external endpoint.
"""
import argparse
import contextlib
import hashlib
import http.cookiejar
import json
import pathlib
import re
import shutil
import socket
import sqlite3
import subprocess
import tempfile
import time
import urllib.error
import urllib.parse
import urllib.request


def args():
    cli = argparse.ArgumentParser(description=__doc__)
    cli.add_argument('--base', required=True, type=pathlib.Path)
    cli.add_argument('--candidate', required=True, type=pathlib.Path)
    return cli.parse_args()


def port():
    with socket.socket() as listener:
        listener.bind(('127.0.0.1', 0))
        return listener.getsockname()[1]


@contextlib.contextmanager
def service(binary, directory, p):
    proc = subprocess.Popen(
        [str(binary.resolve()), '-config', 'fixture.json', '-db', 'fixture.db', '-port', str(p)],
        cwd=directory, stdin=subprocess.DEVNULL, stdout=subprocess.DEVNULL, stderr=subprocess.PIPE,
    )
    try:
        status_url = f'http://127.0.0.1:{p}/api/live'
        opener = urllib.request.build_opener(urllib.request.ProxyHandler({}))
        for _ in range(120):
            try:
                opener.open(status_url, timeout=.15)
            except urllib.error.HTTPError as hit:
                assert hit.code == 401
                break
            except OSError:
                if proc.poll() is not None:
                    raise RuntimeError(proc.stderr.read().decode())
                time.sleep(.04)
        else:
            raise TimeoutError('fixture did not listen')
        yield
    finally:
        proc.terminate()
        try:
            proc.wait(8)
        except subprocess.TimeoutExpired:
            proc.kill()
            proc.wait()
        proc.stderr.close()


def hash_file(path):
    return hashlib.sha256(path.read_bytes()).hexdigest()


def schema_for_candidate():
    root = pathlib.Path(__file__).resolve().parents[1]
    parts = []
    for name, label in [('jobs', 'JobTable'), ('report', 'EvidenceTable'), ('history', 'HistoryTables'), ('pair', 'PairTable')]:
        content = (root / f'health_v65_{name}.go').read_text()
        literal = re.search(rf'const v65{label} = `([^`]*)`', content)
        assert literal is not None, name
        parts.append(literal.group(1))
    return '\n'.join(parts)


def main():
    options = args()
    p = port()
    base = f'http://127.0.0.1:{p}'
    jar = http.cookiejar.CookieJar()
    opener = urllib.request.build_opener(urllib.request.ProxyHandler({}), urllib.request.HTTPCookieProcessor(jar))
    now = int(time.time()) // 60 * 60
    node = 'Rollback fixture'
    first_at = now - 1800
    metrics = [(node, 'tcp/fixture', 60, first_at + 60 * i, 11 + i, 1, 1) for i in range(12)]
    with tempfile.TemporaryDirectory(prefix='vpslens65-rollback-fixture.') as tmp:
        root = pathlib.Path(tmp)
        (root / 'fixture.json').write_text(json.dumps({'Name':node, 'Targets':{}, 'Returns':{}, 'ICMP':{}, 'HealthServices':{}}))
        db_file = root / 'fixture.db'
        key = root / 'fixture.db.key'
        backup_db = root / 'baseline.sqlite'
        backup_key = root / 'baseline.key'
        def assert_history():
            q = urllib.parse.urlencode({'node':node,'metric':'tcp/fixture','range':'1h'})
            with opener.open(base+'/api/history?'+q,timeout=3) as response:
                response_data = json.load(response)
            seen = {v['T']:v['V'] for v in response_data['Points'] if v['V'] is not None}
            assert seen and all(seen[ts] == score for _,_,_,ts,score,_,_ in metrics), seen

        with service(options.base,root,p):
            with sqlite3.connect(db_file) as db:
                db.executemany('INSERT INTO samples VALUES (?,?,?,?,?,?,?)',metrics)
            secret = key.read_text().strip()
            r = urllib.request.Request(base+'/api/login',data=json.dumps({'Key':secret,'Remember':False}).encode(),
                         headers={'X-VPSLens':'1','Content-Type':'application/json'})
            assert opener.open(r,timeout=3).status == 204
            assert_history()
        with sqlite3.connect(db_file) as db, sqlite3.connect(backup_db) as target:
            db.backup(target)
            assert target.execute('PRAGMA integrity_check').fetchone() == ('ok',)
        shutil.copy2(key,backup_key)
        digests=(hash_file(backup_db),hash_file(backup_key))

        # Apply the same additive literals used by v65JobStore.initialize.
        # A real full check remains disabled; this is a compatibility test,
        # not evidence of WAN authorization or raw-socket access.
        with sqlite3.connect(db_file) as db:
            db.executescript(schema_for_candidate())
            assert db.execute('SELECT count(*) FROM health_full_runs').fetchone()==(0,)
            job = 'fixture-interrupted-2026'
            db.execute('INSERT INTO health_full_runs(id,stamp,updated,stage,done,total,bytes,state) VALUES (?,?,?,?,?,?,?,?)',
                       (job, now-50, now-49, 1, 1, 1, 4096, 'running'))
            db.execute('INSERT INTO health_full_evidence(run_id,stage,slot,body) VALUES(?,?,?,?)',
                       (job, 1, 'local', json.dumps({'Stage':1,'Slot':'local','Local':{'MTU':1500}})))
        with service(options.candidate,root,p):
            assert_history()
            with opener.open(base+'/api/health/full?id='+job+'&report=1',timeout=3) as response:
                report = json.load(response)
            assert report['Ready'] is False and report['Unavailable'] == 'approval-unavailable', report
            assert report['Run']['State'] == 'interrupted' and report['Run']['Bytes'] == 4096, report
            assert report['Evidence'][0]['Local']['MTU'] == 1500, report
            assert hash_file(key)==digests[1]
        with sqlite3.connect(db_file) as db:
            assert db.execute('PRAGMA integrity_check').fetchone() == ('ok',)
            cur=db.execute("SELECT * FROM samples WHERE series='tcp/fixture' ORDER BY stamp")
            assert cur.fetchall()==metrics

        # The old binary can also read after additive migration without
        # restoring a snapshot, separately from exercising cold restore.
        with service(options.base,root,p):
            assert_history()
        for suffix in ('-wal','-shm'):
            pathlib.Path(str(db_file)+suffix).unlink(missing_ok=True)
        shutil.copy2(backup_db,db_file)
        shutil.copy2(backup_key,key)
        assert (hash_file(db_file),hash_file(key))==digests
        with service(options.base,root,p):
            assert_history()
        assert (hash_file(backup_db),hash_file(backup_key))==digests
        print('PASS: real base/candidate/rollback binaries; 12 fixture history samples, existing login, additive schema, cold-restore hashes')


if __name__ == '__main__':
    main()
