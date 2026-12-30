#!/usr/bin/env python3
"""Optional local, low-rate quality collector. No default network targets."""
import argparse, fcntl, hashlib, ipaddress, json, math, os, re
import socket, sqlite3, ssl, subprocess, tempfile, time
from pathlib import Path
from collections import Counter
MAX_DB_PAGES=16384
MAX_SNAPSHOT=2_000_000
LABEL=re.compile(r"^[\w .-]{1,64}$",re.UNICODE)
def load(path):
    c=json.loads(Path(path).read_text())
    if set(c)-{"schema","targets","interval","retention_days","snapshot","database","own_ips","external_lookups","forward_locations"} or c.get("schema")!=1:
        raise ValueError("invalid configuration schema")
    for k in ("snapshot","database"):
        if not Path(c[k]).is_absolute(): raise ValueError("absolute local path required")
    if not 300<=c.get("interval",300)<=86400 or not 1<=c.get("retention_days",30)<=90: raise ValueError("invalid interval/retention")
    targets=c.get("targets",[])
    if len(targets)>186: raise ValueError("too many targets")
    ids=set()
    for t in targets:
        if set(t)-{"label","region","carrier","family","address","port","kind","authorization","tls_name"} or not t.get("authorization"):
            raise ValueError("explicit target authorization required")
        if not all(LABEL.fullmatch(t.get(k,"")) for k in ("label","region","carrier")): raise ValueError("invalid label")
        a=ipaddress.ip_address(t["address"])
        if not a.is_global or a.version!=t["family"] or t["port"] not in (80,443) or t["kind"] not in ("tcp","route","tls"):
            raise ValueError("invalid public endpoint")
        if t["kind"]=="tls" and not re.fullmatch(r"[A-Za-z0-9.-]{1,253}",t.get("tls_name","")): raise ValueError("TLS name required")
        key=(t["label"],t["family"],t["kind"])
        if key in ids: raise ValueError("duplicate target")
        ids.add(key)
    if len(c.get("own_ips",[]))>2: raise ValueError("at most one address per family")
    for a in c.get("own_ips",[]):
        if not ipaddress.ip_address(a).is_global: raise ValueError("invalid source IP")
    if c.get("external_lookups",False) not in (True,False): raise ValueError("invalid external lookups")
    loc=c.get("forward_locations",[])
    if len(loc)>12 or (loc and not c.get("external_lookups")): raise ValueError("forward probes require explicit external lookup opt-in and at most 12 locations")
    for l in loc:
        if set(l)!={"country","city","asn"} or not re.fullmatch(r"[A-Z]{2}",l["country"]) or not LABEL.fullmatch(l["city"]) or not isinstance(l["asn"],int) or not 0<l["asn"]<2**32: raise ValueError("invalid external probe location")
    return c
def generation(t):
    return hashlib.sha256(json.dumps({k:t[k] for k in ("label","region","carrier","family","address","port","kind")},sort_keys=True).encode()).hexdigest()[:16]
def probe(t):
    out={"status":"failed"}
    a=ipaddress.ip_address(t["address"])
    try:
        if t["kind"]=="route":
            # TCP MTR: no raw addresses in publication, terminal identity checked.
            raw=subprocess.check_output(["mtr","-4" if a.version==4 else "-6","-n","-j","-z","-T","-P",str(t["port"]),"-c","3","-i","1","-m","28",str(a)],timeout=35,stderr=subprocess.DEVNULL)
            hops=json.loads(raw)["report"]["hubs"]
            terminal=bool(hops and hops[-1].get("host")==str(a) and hops[-1].get("Loss%",100)<100)
            def asn(h):
                m=re.fullmatch(r"AS(\d+)",str(h.get("ASN","")))
                return int(m.group(1)) if m else None
            return {"status":"reached" if terminal else "unconfirmed","reached":terminal,"hops":[{"ttl":i+1,"asn":asn(h),"ms":h.get("Avg") if h.get("Loss%",100)<100 else None,"loss":h.get("Loss%")} for i,h in enumerate(hops[:28])]}
        fam=socket.AF_INET if a.version==4 else socket.AF_INET6
        with socket.socket(fam,socket.SOCK_STREAM) as sock:
            sock.settimeout(2);start=time.monotonic();sock.connect((str(a),t["port"]))
            out["ms"]=round((time.monotonic()-start)*1000,2)
            if t["kind"]=="tls":
                start=time.monotonic()
                with ssl.create_default_context().wrap_socket(sock,server_hostname=t["tls_name"]) as tls:
                    out["tls_ms"]=round((time.monotonic()-start)*1000,2)
            out["status"]="ok"
    except (OSError,ValueError,KeyError,subprocess.SubprocessError):
        pass
    return out
def summarize(rows,planned):
    values=sorted(r["ms"] for r in rows if r.get("status")=="ok" and isinstance(r.get("ms"),(int,float)))
    return {"planned":planned,"observed":len(rows),"success":len(values),
            "failed":sum(r.get("status")=="failed" for r in rows),
            "missing":max(0,planned-len(rows)),
            "p50":values[math.ceil(len(values)*.5)-1] if values else None,
            "p95":values[math.ceil(len(values)*.95)-1] if values else None}
def host_sample(db,now):
    try:
        cpu=[int(x) for x in Path("/proc/stat").read_text().splitlines()[0].split()[1:9]]
        prev=db.execute("select body from host order by t desc limit 1").fetchone()
        steal=None
        if prev:
            old=json.loads(prev[0])["ticks"];dt=sum(cpu)-sum(old)
            if dt>0 and cpu[7]>=old[7]:steal=round((cpu[7]-old[7])*100/dt,3)
        db.execute("insert or replace into host values(?,?)",(now,json.dumps({"ticks":cpu,"steal":steal,"load":os.getloadavg()[0]})))
    except (OSError,ValueError,IndexError):pass
def save_snapshot(c,db,now):
    interval=c.get("interval",300); start=now-86400+interval
    result={"schema":1,"at":now,"series":[],"routes":[],"external":[],"host":[dict(at=ts,steal=r.get("steal"),load=r.get("load")) for ts,b in db.execute("select t,body from host where t>=? order by t",(start,)) for r in [json.loads(b)]]}
    for t in c.get("targets",[]):
        gen=generation(t)
        rows=[(ts,json.loads(body)) for ts,body in db.execute("select t,body from samples where generation=? and t>=? and t<=? order by t",(gen,start,now))]
        meta={k:t[k] for k in ("label","region","carrier","family","kind")}
        meta["generation"]=gen
        if t["kind"]=="route":
            result["routes"].append(dict(meta,history=[dict(at=ts,**r) for ts,r in rows[-10:]]));continue
        # A generation history starts at the first planned slot, never before.
        first=db.execute("select first from generations where id=?",(gen,)).fetchone()[0]
        planned=max(0,(now-max(start,first))//interval+1)
        result["series"].append(dict(meta,summary=summarize([r for _,r in rows],planned),history=[dict(at=ts,**r) for ts,r in rows]))
    result["external"]=[json.loads(r[0]) for r in db.execute("select body from external order by t desc limit 120")]
    raw=json.dumps(result,separators=(",",":"),allow_nan=False).encode()
    if len(raw)>MAX_SNAPSHOT: raise ValueError("snapshot exceeds size limit")
    path=Path(c["snapshot"])
    with tempfile.NamedTemporaryFile(dir=path.parent,delete=False) as f:
        f.write(raw);f.flush();os.fsync(f.fileno());tmp=f.name
    try: os.chmod(tmp,0o640);os.replace(tmp,path)
    finally:
        if os.path.exists(tmp):os.unlink(tmp)
def run(c):
    os.umask(0o077)
    interval=c.get("interval",300);now=int(time.time())//interval*interval
    lock=open(c["database"]+".lock","a")
    try: fcntl.flock(lock,fcntl.LOCK_EX|fcntl.LOCK_NB)
    except BlockingIOError: return
    db=sqlite3.connect(c["database"],timeout=1)
    try:
        db.execute("pragma max_page_count="+str(MAX_DB_PAGES))
        db.executescript("create table if not exists samples(t integer,generation text,body text,primary key(t,generation));create table if not exists generations(id text primary key,first integer);create table if not exists external(t integer,body text);create table if not exists host(t integer primary key,body text);")
        started=time.monotonic()
        with db:
            db.execute("delete from external where t<?",(now-30*86400,))
            db.execute("delete from host where t<?",(now-c.get("retention_days",30)*86400,))
            host_sample(db,now)
            db.execute("delete from samples where t<?",(now-c.get("retention_days",30)*86400,))
            targets=c.get("targets",[])
            # Rotate starting position so a tight elapsed-time budget cannot starve the same targets.
            offset=(now//interval)%max(1,len(targets))
            for t in targets[offset:]+targets[:offset]:
                gen=generation(t);db.execute("insert or ignore into generations values(?,?)",(gen,now))
                if db.execute("select 1 from samples where t=? and generation=?",(now,gen)).fetchone():continue
                # At most one path trace per configured target per hour.
                if t["kind"]=="route" and db.execute("select 1 from samples where generation=? and t>?",(gen,now-3600)).fetchone():continue
                if os.getloadavg()[0]>1.5 or time.monotonic()-started>min(120,interval/2):continue
                r=probe(t)
                db.execute("insert into samples values(?,?,?)",(now,gen,json.dumps(r,allow_nan=False)))
            db.execute("delete from generations where id not in (select distinct generation from samples) and first<?",(now-c.get("retention_days",30)*86400,))
        save_snapshot(c,db,now)
        if c.get("external_lookups") and not db.execute("select 1 from external where t>=?",(now-86400,)).fetchone():
            from external import collect
            with db:
                for r in collect(now,c.get("own_ips",[]),c.get("forward_locations",[])):
                    db.execute("insert into external values(?,?)",(now,json.dumps(r)))
            save_snapshot(c,db,now)
    finally:
        db.close();lock.close()
if __name__=="__main__":
    p=argparse.ArgumentParser();p.add_argument("config");p.add_argument("--validate",action="store_true");args=p.parse_args()
    config=load(args.config)
    if not args.validate:run(config)
