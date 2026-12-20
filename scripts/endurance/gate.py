"""Independent acceptance check for a two-hour Pi5 browser run."""
import json
import math
import statistics as stats
from pathlib import Path
from time import time


def require(condition, reason):
    if not condition:
        raise ValueError(reason)


def read_rows(path):
    return [json.loads(line) for line in path.read_text().splitlines()]


def verify(folder, expected, now=None):
    now = time() if now is None else now
    window = json.loads((folder / 'window.json').read_text())
    base, start = window['base'], window['start']
    require(window['build'] == expected and now >= start + 7200, 'wrong build or unfinished test')
    require(base['ready'] == len(base['pods']) == 6 and not base['late'], 'unhealthy baseline')
    rows = read_rows(folder / 'samples.jsonl')
    require(len(rows) == 241, 'need 241 samples')
    for i, row in enumerate(rows):
        require(row['i'] == i and abs(row['time'] - start - i * 30) <= 10, f'gap at {i}')
        require(not row['alerts'] and row['oom'] == 0 and 0 < row['working'] < 192 and
                0 < row['temp'] < 80 and row['disk'] >= 5 and row['available'] >= 512, f'resource failure at {i}')
        if i:
            require(row['cpu'] >= rows[i-1]['cpu'] and math.isfinite(row['mcores']) and row['mcores'] >= 0, 'counter reset')
        if i % 10 == 0:
            require(row['identity'] == base and row['health'][0] == 200 and row['inventory'][0] == 401, f'probe failed at {i}')
    require(rows[-1]['time'] >= start + 7200, 'last reading too early')
    result = json.loads((folder / 'result.json').read_text())
    require(result['from_utc'] == window['from_utc'] and result['to_utc'] == window['until_utc'] and
            result['continuous'] and result['status'] == 'Passed' and result['samples'] == 241 and
            result['health_ms']['n'] == 25 and not any(result[k] for k in ('alerts','slow_sql','lost_leases')),
            'host observer failed')
    memory = [row['working'] for row in rows]
    growth = stats.median(memory[-120:]) - stats.median(memory[:120])
    require(growth <= 16 and abs(result['working_growth_MiB']-growth) < .001, 'memory trend')
    cycles = read_rows(folder / 'browser.jsonl')
    require(len(cycles) == 20, 'need 20 browser cycles')
    times = []
    for i, cycle in enumerate(cycles):
        due = start + 600 + i*300
        require(cycle['i'] == i and cycle['build'] == expected and
                due-1 <= cycle['start'] <= due+15 and cycle['start'] <= cycle['end'] <= due+120,
                f'wrong browser timing or build at {i}')
        require(cycle['apiReads'] >= 6 and cycle['failures'] == 0 and cycle['mode'] == 'live',
                f'live API evidence missing at {i}')
        require(set(cycle['steps']) == {'dashboard','refresh','scoped','all','reconnect','discover'},
                f'missing step at {i}')
        times.extend(cycle['steps'].values())
    require(all(0 <= ms <= 30000 for ms in times), 'step over 30 seconds')
    return dict(status='Passed', build=expected, start=start, samples=len(rows), checks=25,
                browser_cycles=len(cycles), paged=sum(c['paged'] for c in cycles),
                api_reads=sum(c['apiReads'] for c in cycles), median_step_ms=stats.median(times),
                p95_step_ms=sorted(times)[int(.95*(len(times)-1))], peak_MiB=max(memory),
                growth_MiB=round(growth,3), mean_mCPU=round(stats.mean(r['mcores'] for r in rows[1:]),3),
                idle_before_MiB=stats.median(memory[:20]), idle_after_MiB=stats.median(memory[-20:]))


if __name__ == '__main__':
    import sys
    print(json.dumps(verify(Path(sys.argv[1]), sys.argv[2]), indent=2))
