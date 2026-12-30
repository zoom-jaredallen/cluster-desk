"""Independent acceptance check for a two-hour Pi5 browser run."""
import argparse
import json
import math
import statistics as stats
from datetime import datetime, timedelta
from pathlib import Path
from time import time

TOPOLOGIES = {'legacy-six': 6, 'reference-seven': 7}
COUNTERS = ('cpu', 'iowait', 'nvme_sectors', 'sd_sectors')
STEPS = {'dashboard', 'refresh', 'scoped', 'all', 'reconnect', 'discover'}


class GateFailure(ValueError):
    """Controlled diagnostic without raw evidence or credentials."""


def require(condition, reason):
    if not condition:
        raise GateFailure(reason)


def counter(value):
    return type(value) is int and value >= 0


def number(value):
    return type(value) in (int, float) and math.isfinite(value)


def utc_matches(text, epoch):
    stamp = datetime.fromisoformat(text)
    return stamp.utcoffset() == timedelta(0) and abs(stamp.timestamp() - epoch) < .001


def check_identity(identity, count):
    require(set(identity) == {'boot', 'pod', 'container', 'claim', 'pods', 'ready', 'restarts', 'leases', 'late'},
            'wrong identity schema')
    pods = identity['pods']
    require(isinstance(pods, list) and len(pods) == count and len(set(pods)) == count and
            identity['pod'] in pods, 'missing or duplicate Pod')
    identifiers = pods + [identity[k] for k in ('boot', 'container', 'claim')]
    require(all(isinstance(s, str) and s and s.strip() == s for s in identifiers), 'missing identity')
    require(counter(identity['restarts']) and counter(identity['leases']) and counter(identity['ready'])
            and identity['ready'] == count and identity['late'] == [], 'unhealthy identity')


def check_window(manifest, window, expected, now):
    # Never infer the expected set or cardinality from a run under test.
    require(set(manifest) == {'schema', 'topology', 'build', 'identity'} and manifest['schema'] == 'pi5/v1'
            and manifest['topology'] in TOPOLOGIES, 'unknown observer schema or topology')
    count = TOPOLOGIES[manifest['topology']]
    check_identity(manifest['identity'], count)
    check_identity(window['base'], count)
    require(window['base'] == manifest['identity'], 'wrong target or changed preflight identity')
    require(isinstance(expected, str) and expected.strip() and
            window['build'] == manifest['build'] == expected, 'wrong build')
    start = window['start']
    require(number(start) and now >= start + 7200 and utc_matches(window['from_utc'], start)
            and utc_matches(window['until_utc'], start + 7200), 'wrong window or unfinished test')
    return count


def probe(pair, status):
    return len(pair) == 2 and pair[0] == status and number(pair[1]) and pair[1] >= 0


def check_samples(rows, window, now, count):
    require(len(rows) == 241, 'need 241 samples')
    for i, row in enumerate(rows):
        stamp = row['time']
        require(counter(row['i']) and row['i'] == i and number(stamp) and stamp <= now and
                abs(stamp - window['start'] - i * 30) <= 10 and utc_matches(row['utc'], stamp), f'gap at {i}')
        require(row['alerts'] == [] and counter(row['oom']) and row['oom'] == 0 and
                all(number(row[k]) for k in ('working', 'temp', 'disk', 'available')) and
                0 < row['working'] < 192 and 0 < row['temp'] < 80 and row['disk'] >= 5 and
                row['available'] >= 512, f'resource failure at {i}')
        for key in COUNTERS:
            require(counter(row[key]) and (i == 0 or row[key] >= rows[i-1][key]), f'counter reset at {i}')
        if i:
            require(number(row['mcores']) and row['mcores'] >= 0, f'invalid CPU usage at {i}')
        if i % 10 == 0:
            check_identity(row['identity'], count)
            require(row['identity'] == window['base'] and probe(row['health'], 200)
                    and probe(row['inventory'], 401), f'probe failed at {i}')
        else:
            require(not {'identity', 'health', 'inventory'}.intersection(row), f'off-cadence probe at {i}')
    require(rows[-1]['time'] >= window['start'] + 7200, 'last reading too early')


def check_result(result, window, memory):
    require(result['from_utc'] == window['from_utc'] and result['to_utc'] == window['until_utc'] and
            result['continuous'] is True and result['status'] == 'Passed' and result['samples'] == 241 and
            result['health_ms']['n'] == 25 and all(counter(result[k]) and result[k] == 0
            for k in ('alerts', 'slow_sql', 'lost_leases')), 'host observer failed')
    growth = stats.median(memory[-120:]) - stats.median(memory[:120])
    require(growth <= 16 and number(result['working_growth_MiB']) and
            abs(result['working_growth_MiB']-growth) < .001, 'memory trend')
    return growth


def check_cycles(cycles, start, expected):
    require(len(cycles) == 20, 'need 20 browser cycles')
    times = []
    for i, cycle in enumerate(cycles):
        due = start + 600 + i*300
        require(counter(cycle['i']) and cycle['i'] == i and cycle['build'] == expected and
                due-1 <= cycle['start'] <= due+15 and cycle['start'] <= cycle['end'] <= due+120,
                f'wrong browser timing or build at {i}')
        require(counter(cycle['apiReads']) and cycle['apiReads'] >= 6 and counter(cycle['failures']) and
                cycle['failures'] == 0 and cycle['mode'] == 'live' and isinstance(cycle['paged'], bool),
                f'live API evidence missing at {i}')
        require(isinstance(cycle['steps'], dict) and set(cycle['steps']) == STEPS, f'missing step at {i}')
        times.extend(cycle['steps'].values())
    require(all(number(ms) and 0 <= ms <= 30000 for ms in times), 'step over 30 seconds')
    return times


def read_rows(path):
    return [json.loads(line) for line in path.read_text().splitlines()]


def verify(folder, expected, manifest, now=None):
    now = time() if now is None else now
    try:
        window = json.loads((folder / 'window.json').read_text())
        count = check_window(manifest, window, expected, now)
        rows = read_rows(folder / 'samples.jsonl')
        check_samples(rows, window, now, count)
        memory = [row['working'] for row in rows]
        growth = check_result(json.loads((folder / 'result.json').read_text()), window, memory)
        cycles = read_rows(folder / 'browser.jsonl')
        times = check_cycles(cycles, window['start'], expected)
    except (KeyError, IndexError, TypeError, OverflowError) as exc:
        raise ValueError('incomplete or malformed evidence') from exc
    return dict(status='Passed', build=expected, schema=manifest['schema'], topology=manifest['topology'],
                start=window['start'], samples=len(rows), checks=25, browser_cycles=len(cycles),
                paged=sum(c['paged'] for c in cycles), api_reads=sum(c['apiReads'] for c in cycles),
                median_step_ms=stats.median(times), p95_step_ms=sorted(times)[int(.95*(len(times)-1))],
                peak_MiB=max(memory), growth_MiB=round(growth, 3),
                mean_mCPU=round(stats.mean(r['mcores'] for r in rows[1:]), 3),
                idle_before_MiB=stats.median(memory[:20]), idle_after_MiB=stats.median(memory[-20:]))


if __name__ == '__main__':
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('folder', type=Path)
    parser.add_argument('build', help='independently verified revision')
    parser.add_argument('--manifest', type=Path, required=True, help='reviewed preflight identity and topology')
    args = parser.parse_args()
    try:
        report = verify(args.folder, args.build, json.loads(args.manifest.read_text()))
    except GateFailure as exc:
        parser.exit(1, f'Endurance verification failed. {exc}\n')
    except (OSError, ValueError):
        # Parsing errors may contain private observer data.
        parser.exit(1, 'Endurance verification failed. Check the preflight, evidence and thresholds privately.\n')
    print(json.dumps(report, indent=2))
