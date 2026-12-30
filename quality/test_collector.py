import json, pathlib, sqlite3, tempfile, unittest
from unittest.mock import patch
import collect
import external
class QualityTests(unittest.TestCase):
    def fixture(self,root):
        return dict(schema=1,targets=[],interval=300,retention_days=30,database=str(root/"quality.sqlite"),snapshot=str(root/"snapshot.json"),own_ips=[],external_lookups=False,forward_locations=[])
    def test_empty_no_network(self):
        with tempfile.TemporaryDirectory() as tmp:
            r=pathlib.Path(tmp);c=self.fixture(r)
            with patch("collect.probe",side_effect=AssertionError("unexpected network")):
                collect.run(c)
            out=json.loads((r/"snapshot.json").read_text())
            self.assertEqual(out["series"],[])
            self.assertEqual(out["external"],[])
    def test_missing(self):
        r=collect.summarize([{"status":"ok","ms":4},{"status":"failed"},{"status":"ok","ms":2}],5)
        self.assertEqual(r,dict(planned=5,observed=3,success=2,failed=1,missing=2,p50=2,p95=4))
    def test_target_guard(self):
        with tempfile.TemporaryDirectory() as tmp:
            p=pathlib.Path(tmp);c=self.fixture(p)
            t=dict(label="Fixture",region="Test",carrier="ISP",family=4,address="127.0.0.1",port=443,kind="tcp",authorization="owner")
            c["targets"]=[t];f=p/"input.json";f.write_text(json.dumps(c))
            with self.assertRaises(ValueError):collect.load(f)
            t["address"]="192.0.2.1";del t["authorization"];f.write_text(json.dumps(c))
            with self.assertRaises(ValueError):collect.load(f)
    def test_daily_generation_and_idempotency(self):
        with tempfile.TemporaryDirectory() as tmp:
            root=pathlib.Path(tmp);c=self.fixture(root)
            # Documentation-only address. Bypass load solely for the isolated
            # mock; the real configuration validator rejects it.
            c["targets"]=[dict(label="Fixture",region="Example",carrier="ISP",family=4,address="192.0.2.1",port=443,kind="tcp",authorization="synthetic")]
            when=86400*100-300
            with patch("collect.time.time",return_value=when),patch("collect.os.getloadavg",return_value=(0,0,0)),patch("collect.probe",return_value={"status":"ok","ms":123}) as probe:
                collect.run(c);collect.run(c)
                self.assertEqual(probe.call_count,1)
            first=json.loads((root/"snapshot.json").read_text())["series"][0]["generation"]
            with patch("collect.time.time",return_value=when+300),patch("collect.os.getloadavg",return_value=(0,0,0)),patch("collect.probe",return_value={"status":"failed"}):
                collect.run(c)
            series=json.loads((root/"snapshot.json").read_text())["series"][0]
            self.assertEqual(series["generation"],first)
            self.assertEqual(series["daily"][0]["planned"],1)
            self.assertEqual(series["daily"][0]["p95"],123)
            c["interval"]=600
            with patch("collect.time.time",return_value=when+600),patch("collect.os.getloadavg",return_value=(0,0,0)),patch("collect.probe",return_value={"status":"ok","ms":20}):
                collect.run(c)
            self.assertNotEqual(json.loads((root/"snapshot.json").read_text())["series"][0]["generation"],first)
    def test_dense_national_snapshot_is_bounded(self):
        with tempfile.TemporaryDirectory() as tmp:
            root=pathlib.Path(tmp);c=self.fixture(root); now=86400*100
            c["targets"]=[dict(label=f"Region {i} carrier {j}",region=f"Region {i}",carrier=f"Carrier {j}",family=f,address="192.0.2.1" if f==4 else "2001:db8::1",port=443,kind="tcp",authorization="synthetic fixture") for i in range(31) for j in range(3) for f in (4,6)]
            key=b"fixture-key"
            db=sqlite3.connect(c["database"])
            db.executescript("create table samples(t integer,generation text,body text,primary key(t,generation));create table generations(id text primary key,first integer);create table external(t integer,body text);create table daily(day integer,generation text,body text);create table host(t integer,body text);")
            for target in c["targets"]:
                gen=collect.generation(target,300,key)
                db.execute("insert into generations values(?,?)",(gen,now-287*300))
                db.executemany("insert into samples values(?,?,?)",[(now-n*300,gen,'{"status":"ok","ms":143.22}') for n in range(288)])
            db.commit()
            collect.save_snapshot(c,db,now,key)
            db.close()
            raw=(root/"snapshot.json").read_bytes();out=json.loads(raw)
            self.assertLess(len(raw),collect.MAX_SNAPSHOT)
            self.assertEqual(len(out["series"]),186)
            for r in out["series"]:
                self.assertEqual(r["summary"]["planned"],288)
                self.assertEqual(r["summary"]["observed"],288)
                self.assertEqual(len(r["history"]),48)
            self.assertNotIn("192.0.2.1",raw.decode())
            self.assertNotIn("2001:db8::1",raw.decode())
    def test_bgp_redaction(self):
        import ipaddress
        with patch("external.ripe",side_effect=[{"prefix":"192.0.2.0/24","asns":[15169]},{"status":"valid"},{"bgp_state":[{"target_prefix":"192.0.2.0/24","source_id":"1-192.0.2.2","path":[64500,15169]}]}]):
            x=external.bgp(10,ipaddress.ip_address("192.0.2.1"))
        self.assertEqual(x["observed_paths"],1)
        self.assertNotIn("192.0.2.",json.dumps({k:v for k,v in x.items() if not k.startswith("_")}))
if __name__=="__main__": unittest.main()
