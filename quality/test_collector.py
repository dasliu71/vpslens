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
    def test_bgp_redaction(self):
        import ipaddress
        with patch("external.ripe",side_effect=[{"prefix":"192.0.2.0/24","asns":[15169]},{"status":"valid"},{"bgp_state":[{"target_prefix":"192.0.2.0/24","source_id":"1-192.0.2.2","path":[64500,15169]}]}]):
            x=external.bgp(10,ipaddress.ip_address("192.0.2.1"))
        self.assertEqual(x["observed_paths"],1)
        self.assertNotIn("192.0.2.",json.dumps(x))
        self.assertNotIn("192.0.2.",json.dumps(x))
if __name__=="__main__": unittest.main()
