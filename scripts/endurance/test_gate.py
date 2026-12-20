import json
import tempfile
import unittest
from pathlib import Path
from gate import verify


class Gate(unittest.TestCase):
    def setUp(self):
        tmp = tempfile.TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        self.root = Path(tmp.name)
        base = dict(ready=6, pods=list(range(6)), late=[], pod='A')
        self.write('window', dict(start=0, build='trial', base=base, from_utc='a', until_utc='b'))
        self.write('result', dict(from_utc='a', to_utc='b', samples=241, continuous=True, alerts=0,
                  slow_sql=0, lost_leases=0, status='Passed', working_growth_MiB=0, health_ms={'n':25}))
        self.rows = [dict(i=i,time=i*30,alerts=[],cpu=i,mcores=.2,oom=0,temp=50,working=14,
                    disk=100,available=1024,identity=base,health=[200],inventory=[401]) for i in range(241)]
        self.cycles = [dict(i=i,start=600+i*300,end=608+i*300,build='trial',apiReads=10,failures=0,
                      mode='live',paged=False,steps=dict.fromkeys('dashboard refresh scoped all reconnect discover'.split(),200))
                      for i in range(20)]

    def write(self, name, obj):
        (self.root/(name+'.json')).write_text(json.dumps(obj))

    def check(self, now=7200):
        for name, rows in [('browser',self.cycles),('samples',self.rows)]:
            (self.root/(name+'.jsonl')).write_text(''.join(json.dumps(r)+'\n' for r in rows))
        return verify(self.root,'trial',now)

    def test_pass(self):
        self.assertEqual(self.check()['browser_cycles'], 20)

    def test_incomplete(self):
        with self.assertRaises(ValueError):
            self.check(7199)
        self.cycles.pop()
        with self.assertRaises(ValueError):
            self.check()

    def test_bad_evidence(self):
        for row, patch in [(self.rows[60], dict(identity={})), (self.rows[90], dict(inventory=[200])),
                           (self.rows[32], dict(oom=1)), (self.rows[33],dict(time=3000)),
                           (self.cycles[5],dict(steps={})), (self.cycles[0],dict(mode='fixture')),
                           (self.cycles[0],dict(build='other')), (self.cycles[8],dict(failures=1))]:
            old = row.copy()
            row.update(patch)
            with self.subTest(patch=patch), self.assertRaises(ValueError):
                self.check()
            row.update(old)
