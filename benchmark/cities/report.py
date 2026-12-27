"""Recreate the tables and verify every repetition, including reachability."""
from collections import Counter, defaultdict
from pathlib import Path
from statistics import median
import csv
import math

algorithms = ['astar','dijkstra','bidirectional','weighted','alt']
for mode in ['car','bike']:
    rows=list(csv.DictReader(Path(__file__).with_name(mode+'.csv').open()))
    groups=defaultdict(list)
    for r in rows:
        groups[r['city'],r['km'],r['azimuth']].append(r)
    assert len(groups)==96
    stats=Counter()
    times=defaultdict(list)
    for key, rr in groups.items():
        statuses={r['status'] for r in rr}
        assert len(statuses)==1
        status=statuses.pop()
        stats[status]+=1
        if status not in ('ok','unreachable'):
            assert len(rr)==1 and rr[0]['rep']=='0'
            continue
        assert len(rr)==25 and {(r['algorithm'],int(r['rep'])) for r in rr}=={(a,n) for a in algorithms for n in range(1,6)}
        if status!='ok':
            continue
        baseline=next(float(r['distance_m']) for r in rr if r['algorithm']=='dijkstra')
        for r in rr:
            m=float(r['distance_m'])
            limit=baseline*(1.25 if r['algorithm']=='weighted' else 1)
            assert baseline-.0001<=m<=limit+.0001
            times[r['algorithm']].append(r)
    print(mode,stats)
    print('| 算法 | p50 毫秒 | p95 毫秒 | 展开数中位数 | 分配 KiB 中位数 | 最大绕行率 |')
    print('|:--|--:|--:|--:|--:|--:|')
    for a in algorithms:
        rr=times[a]
        ms=sorted(int(r['wall_ns'])/1e6 for r in rr)
        p95=ms[math.ceil(len(ms)*0.95)-1]
        states=median(int(r['expanded']) for r in rr)
        kib=median(int(r['alloc_bytes']) for r in rr)/1024
        worst=max(0.,max(float(r['delta_pct']) for r in rr))
        print(f'| {a} | {median(ms):.3f} | {p95:.3f} | {states:g} | {kib:.1f} | {worst:.3f}% |')
