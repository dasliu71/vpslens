"""Opt-in public-data lookup adapters. Raw IPs and peer IDs never published."""
import collections, ipaddress, json, re, subprocess, time, urllib.error, urllib.parse, urllib.request
class NoRedirect(urllib.request.HTTPRedirectHandler):
    def redirect_request(self,*args):return None
opener=urllib.request.build_opener(urllib.request.ProxyHandler({}),NoRedirect())
def fetch(url,body=None,limit=4_000_000):
    req=urllib.request.Request(url,data=json.dumps(body).encode() if body is not None else None,headers={"Accept":"application/json","Content-Type":"application/json","User-Agent":"VPSLens-quality/1"})
    with opener.open(req,timeout=12) as res:
        data=res.read(limit+1)
        if len(data)>limit:raise ValueError("size")
        return data
def ripe(name,**q):
    x=json.loads(fetch("https://stat.ripe.net/data/"+name+"/data.json?"+urllib.parse.urlencode(q)))
    if x.get("status")!="ok":raise ValueError("RIPE status")
    return x["data"]
def active_local():
    j=json.loads(subprocess.check_output(["ip","-j","addr","show","scope","global"],timeout=3))
    return {ipaddress.ip_address(a["local"]) for i in j for a in i.get("addr_info",[]) if a.get("local")}
def record(at,f,kind,label,status,summary,**kwargs):
    return dict(at=at,family=f,kind=kind,label=label,status=status,summary=summary,**kwargs)
def bgp(at,a):
    f=a.version
    n=ripe("network-info",resource=str(a))
    p=ipaddress.ip_network(n["prefix"])
    if a not in p:raise ValueError("prefix mismatch")
    origins=[int(x) for x in n["asns"][:8]]
    states={}
    for o in origins:
        try:
            v=ripe("rpki-validation",resource="AS"+str(o),prefix=str(p))["status"]
            states[o]=v if v in ("valid","invalid_asn","invalid_length","unknown","not-found","not_found") else "unconfirmed"
        except Exception:states[o]="unavailable"
    q=ripe("bgp-state",resource=str(p),rrcs="0,11,12")
    peers={str(x["source_id"]):[int(i) for i in x["path"]] for x in q["bgp_state"] if x["target_prefix"]==str(p)}
    paths=collections.Counter(tuple(x) for x in peers.values())
    summary="; ".join("AS"+str(o)+" RPKI "+v for o,v in states.items())
    return record(at,f,"bgp","RIPE RIS","observed" if paths else "unconfirmed",summary,
                  origins=origins,paths=[{"path":list(path),"count":count} for path,count in paths.most_common(30)],
                  observed_paths=sum(paths.values()),dataset_timestamp=str(q.get("timestamp",""))[:40],_prefix=str(p),_peer_paths=peers)
def risk(at,a):
    f=a.version;url="https://www.spamhaus.org/drop/drop_v6.json" if f==6 else "https://www.spamhaus.org/drop/drop_v4.json"
    rows=[json.loads(line) for line in fetch(url).splitlines() if line.strip()]
    nets=[ipaddress.ip_network(r["cidr"]) for r in rows if "cidr" in r]
    if not nets:raise ValueError("empty feed")
    meta=next((r for r in rows if "timestamp" in r),{})
    date=meta.get("timestamp");copyright=meta.get("copyright")
    if not isinstance(date,(str,int,float)) or not isinstance(copyright,str):raise ValueError("missing feed metadata")
    hit=any(a in n for n in nets)
    return record(at,f,"risk","Spamhaus DROP","listed" if hit else "not_listed",
                  "Listed in DROP" if hit else "Not listed in DROP; not a general reputation score",
                  feed_timestamp=str(date)[:40],credit=copyright[:160],source=url)
def geography(at,a):
    fields="success,ip,country_code,region,city,connection"
    j=json.loads(fetch("https://ipwho.is/"+str(a)+"?fields="+urllib.parse.quote(fields),limit=65536))
    if not j.get("success") or ipaddress.ip_address(j["ip"])!=a:raise ValueError("IP mismatch")
    connection=j.get("connection") or {}
    asn=int(connection["asn"]) if connection.get("asn") else None
    country=str(j.get("country_code",""))[:2]
    city=str(j.get("city",""))[:60]
    region=str(j.get("region",""))[:60]
    return record(at,a.version,"geography","IPWhoIS","observed",f"{country} · {region} · {city}"+(f" · AS{asn}" if asn else "")+" · geolocation only; security fields not available on free endpoint")
def tor(at,a):
    if a.version!=4:return record(at,6,"risk","Tor exit list","unavailable","IPv6 exit-list coverage not established")
    raw=fetch("https://check.torproject.org/torbulkexitlist").decode()
    ips={ipaddress.ip_address(line) for line in raw.splitlines() if line and not line.startswith("#")}
    if len(ips)<10:raise ValueError("invalid exit list")
    return record(at,4,"risk","Tor exit list","listed" if a in ips else "not_listed","Current published Tor exit addresses only")
def forward(at,a,locations):
    """Actual inbound trace to a verified local address; not substituted by BGP."""
    result=[]
    if not locations:return result
    origin="https://api.globalping.io/v1/"
    for i in range(0,len(locations),5):
        batch=locations[i:i+5]
        req={"type":"traceroute","target":str(a),"locations":[{"country":p["country"],"city":p["city"],"asn":p["asn"],"limit":1} for p in batch],"measurementOptions":{"protocol":"ICMP"}}
        try:
            j=json.loads(fetch(origin+"measurements",req,limit=200_000))
            mid=j["id"]
            if not re.fullmatch(r"[A-Za-z0-9_-]{1,80}",mid):raise ValueError("invalid ID")
            for delay in (4,8,12):
                time.sleep(delay);j=json.loads(fetch(origin+"measurements/"+mid))
                if j.get("status")=="finished":break
            if j.get("status")!="finished" or ipaddress.ip_address(j["target"])!=a:raise ValueError("incomplete")
            found=set()
            for r in j.get("results",[]):
                p=r["probe"];key=(p.get("country"),p.get("city"),p.get("asn"))
                allowed={(x["country"],x["city"],x["asn"]) for x in batch}
                if key not in allowed or key in found:continue
                found.add(key);h=r["result"].get("hops",[])[:32];endpoint=False
                if h:
                    try:endpoint=ipaddress.ip_address(h[-1].get("resolvedAddress",""))==a
                    except ValueError:pass
                result.append(record(at,a.version,"forward",f"{key[1]} AS{key[2]}","reached" if endpoint else "unconfirmed","Globalping ICMP; endpoint identity separately checked",hops=[{"ttl":idx+1,"ms":min((tm["rtt"] for tm in z.get("timings",[]) if isinstance(tm.get("rtt"),(float,int))),default=None)} for idx,z in enumerate(h)]))
            for p in batch:
                if (p["country"],p["city"],p["asn"]) not in found:
                    result.append(record(at,a.version,"forward",f'{p["city"]} AS{p["asn"]}',"missing","No matching probe result"))
        except (OSError,KeyError,ValueError,TypeError):
            for p in batch:result.append(record(at,a.version,"forward",f'{p["city"]} AS{p["asn"]}',"unavailable","External measurement unavailable"))
    return result
def collect(at,ips,locations):
    result=[]
    local=active_local()
    for s in ips:
        a=ipaddress.ip_address(s)
        if a not in local:
            result.append(record(at,a.version,"configuration","Local address","unavailable","Configured public address is not assigned to a local interface"));continue
        for k,fn in (("bgp",bgp),("risk",risk),("tor",tor),("geography",geography)):
            try:result.append(fn(at,a))
            except (OSError,KeyError,ValueError,TypeError):result.append(record(at,a.version,k,k,"unavailable","External source unavailable"))
        result.extend(forward(at,a,locations))
    return result
