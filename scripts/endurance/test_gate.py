"""Offline observer fixtures. The independent preflight stays fixed during evidence mutations."""
import copy
import json
import subprocess
import sys
import tempfile
import unittest
from datetime import datetime, timezone
from pathlib import Path

from gate import verify


def utc(timestamp):
    return datetime.fromtimestamp(timestamp, timezone.utc).isoformat()


class Gate(unittest.TestCase):
    def setUp(self):
        tmp = tempfile.TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        self.root = Path(tmp.name)
        self.manifest = json.loads(Path(__file__).with_name('expected.example.json').read_text())
        self.fixture()

    def fixture(self):
        base = copy.deepcopy(self.manifest['identity'])
        self.window = dict(start=0, build='fixture-build', base=base, from_utc=utc(0), until_utc=utc(7200))
        self.result = dict(from_utc=utc(0), to_utc=utc(7200), samples=241, continuous=True, alerts=0,
                           slow_sql=0, lost_leases=0, status='Passed', working_growth_MiB=0, health_ms={'n': 25})
        self.rows = []
        for i in range(241):
            row = dict(i=i, time=i*30, utc=utc(i*30), alerts=[], cpu=i, oom=0, temp=50, working=14,
                       disk=100, available=1024, nvme_sectors=i, sd_sectors=i, iowait=i)
            if i:
                row['mcores'] = .2
            if i % 10 == 0:
                row.update(identity=base, health=[200, 1.5], inventory=[401, 1.5])
            self.rows.append(row)
        self.cycles = [dict(i=i, start=600+i*300, end=608+i*300, build='fixture-build', apiReads=10,
                            failures=0, mode='live', paged=False,
                            steps=dict.fromkeys('dashboard refresh scoped all reconnect discover'.split(), 200))
                       for i in range(20)]

    def write(self):
        for name, data in [('window', self.window), ('result', self.result)]:
            (self.root/(name+'.json')).write_text(json.dumps(data))
        for name, rows in [('browser', self.cycles), ('samples', self.rows)]:
            (self.root/(name+'.jsonl')).write_text(''.join(json.dumps(r)+'\n' for r in rows))

    def check(self, now=7200):
        self.write()
        return verify(self.root, 'fixture-build', self.manifest, now=now)

    def rejects(self, obj, **patches):
        original = obj.copy()
        for key, value in patches.items():
            with self.subTest(key=key), self.assertRaises(ValueError):
                obj[key] = value
                self.check()
            obj.update(original)

    def test_reference_seven(self):
        report = self.check()
        self.assertEqual(report['topology'], 'reference-seven')
        self.assertEqual((report['samples'], report['checks'], report['browser_cycles']), (241, 25, 20))
        self.assertEqual(report['api_reads'], 200)
        self.assertNotIn('fixture-container', json.dumps(report))

    def test_legacy_six(self):
        self.manifest['topology'] = 'legacy-six'
        self.manifest['identity']['pods'].pop()
        self.manifest['identity']['ready'] = 6
        self.fixture()
        self.assertEqual(self.check()['topology'], 'legacy-six')

    def test_topology_and_build_are_explicit(self):
        self.rejects(self.manifest, schema='pi5/v2', topology='unknown', build='other')
        self.rejects(self.manifest, topology='legacy-six')
        self.rejects(self.window, build='other')
        self.manifest['identity']['pods'].pop()
        self.manifest['identity']['ready'] = 6
        self.fixture()
        with self.assertRaises(ValueError):
            self.check()

    def test_invalid_preflight_even_when_window_agrees(self):
        identity = self.manifest['identity']
        pods = identity['pods']
        for key, bad in [('pods', pods[:-1]), ('pods', pods[:-1]+[pods[0]]), ('pods', pods[:-1]+['']),
                         ('pod', 'not-a-member'), ('boot', ''), ('claim', None), ('container', 123),
                         ('ready', 6), ('late', ['stale']), ('leases', -1), ('restarts', -1)]:
            old = identity[key]
            identity[key] = bad
            self.fixture()
            with self.subTest(key=key), self.assertRaises(ValueError):
                self.check()
            identity[key] = old

    def test_wrong_target_even_if_every_sample_agrees(self):
        base = self.window['base']
        self.rejects(base, boot='new-boot', pod='fixture-b', claim='new-claim', container='new-container',
                     pods=base['pods'][:-1]+['new-pod'], restarts=2, leases=3)

    def test_target_change_during_run(self):
        for patch in [dict(restarts=2), dict(leases=1), dict(container='new-container'),
                      dict(ready=6), dict(boot='rebooted'), dict(late=['stale'])]:
            self.rejects(self.rows[60], identity={**self.window['base'], **patch})

    def test_incomplete(self):
        with self.assertRaises(ValueError):
            self.check(7199)
        self.rows.pop()
        with self.assertRaises(ValueError):
            self.check()
        self.fixture()
        self.cycles.pop()
        with self.assertRaises(ValueError):
            self.check()

    def test_timing(self):
        self.rejects(self.rows[7], i=6, time=221, utc=utc(211))
        self.rejects(self.rows[240], time=7199)
        self.rejects(self.window, from_utc=utc(1), until_utc=utc(7199))
        self.rejects(self.cycles[1], i=0, start=899-1, end=1021)
        self.rejects(self.result, from_utc=utc(1), to_utc=utc(7199))

    def test_health(self):
        with self.assertRaises(ValueError):
            self.rows[11]['identity'] = dict(self.window['base'], restarts=2)
            self.check()
        self.rows[11].pop('identity')
        self.rejects(self.rows[10], health=[500, 1], inventory=[200, 1], identity={})
        self.rejects(self.rows[10], health=[200], inventory=[401, -1])
        self.rejects(self.result, health_ms={'n': 24}, continuous=False, alerts=1,
                     slow_sql=1, lost_leases=1, status='Failed', samples=240)

    def test_counter_reset_and_resource_pressure(self):
        self.rejects(self.rows[42], cpu=0, mcores=-1, oom=1, alerts=['failure'], working=192,
                     temp=80, disk=4.9, available=511, nvme_sectors=0, sd_sectors=0, iowait=0)
        self.rejects(self.rows[0], cpu=-1, working=float('nan'), available=float('inf'))

    def test_malformed_metrics(self):
        self.rejects(self.result, working_growth_MiB=False)
        self.rejects(self.cycles[0], steps=list(self.cycles[0]['steps']))

    def test_memory_growth(self):
        for row in self.rows[-120:]:
            row['working'] += 16
        with self.assertRaises(ValueError):
            self.check()
        self.result['working_growth_MiB'] = 16
        self.assertEqual(self.check()['growth_MiB'], 16)
        for row in self.rows[-120:]:
            row['working'] += 1
        self.result['working_growth_MiB'] = 17
        with self.assertRaises(ValueError):
            self.check()

    def test_live_authenticated_cycles(self):
        self.rejects(self.cycles[5], steps={}, mode='smoke', build='other', failures=1, apiReads=5, paged=1)
        self.rejects(self.cycles[5]['steps'], discover=30001, reconnect=-1)
        self.cycles[0].pop('mode')
        with self.assertRaises(ValueError):
            self.check()

    def test_cli_requires_manifest_and_redacts_invalid_evidence(self):
        self.write()
        command = [sys.executable, '-B', str(Path(__file__).with_name('gate.py')), str(self.root), 'fixture-build']
        self.assertNotEqual(subprocess.run(command, capture_output=True).returncode, 0)
        command.extend(['--manifest', str(Path(__file__).with_name('expected.example.json'))])
        passed = subprocess.run(command, capture_output=True, check=True)
        self.assertEqual(json.loads(passed.stdout)['topology'], 'reference-seven')
        self.cycles.pop()
        self.write()
        failed = subprocess.run(command, capture_output=True)
        self.assertIn(b'need 20 browser cycles', failed.stderr)
        (self.root/'window.json').write_text('sensitive-invalid-json')
        failed = subprocess.run(command, capture_output=True)
        self.assertNotEqual(failed.returncode, 0)
        self.assertNotIn(b'sensitive', failed.stderr)
        self.assertNotIn(b'Traceback', failed.stderr)
