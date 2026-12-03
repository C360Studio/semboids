#!/usr/bin/env python3
"""Run sequential A-B-A-B stable/churn comparisons, then interleaved cold starts; requires exclusive host window."""
import argparse
from pathlib import Path
import subprocess
import sys

import load

p = argparse.ArgumentParser(description=__doc__)
p.add_argument('--baseline-binary', type=Path, required=True)
p.add_argument('--baseline-source', type=Path, required=True)
p.add_argument('--baseline-substrate', choices=sorted(load.MODULES), default='semstreams')
p.add_argument('--target-binary', type=Path, required=True)
p.add_argument('--target-source', type=Path, required=True)
p.add_argument('--target-substrate', choices=sorted(load.MODULES), default='semengine')
p.add_argument('--out', type=Path, required=True)
p.add_argument('--cold-starts', type=int, default=3, help='cold starts per arm at graph 30Hz, interleaved')
a = p.parse_args()
a.out.mkdir(parents=True, exist_ok=True)
arms = {'baseline': (a.baseline_binary, a.baseline_source, a.baseline_substrate),
        'target': (a.target_binary, a.target_source, a.target_substrate)}
runs = [(f'{label}-{profile}-{ordinal}', label, profile, hz, churn, ['--activate-after-readiness'], '45')
        for profile, hz, churn in [('stable', '30', '0'), ('churn', '1', '1')]
        for label, ordinal in [('baseline', 1), ('target', 1), ('baseline', 2), ('target', 2)]]
# Cold starts: graph 30Hz from process start, no readiness admission (PR #12 startup item, SemStreams #1447).
runs += [(f'{label}-coldstart-{n}', label, 'stable', '30', '0', [], '30')
         for n in range(1, a.cold_starts + 1) for label in ('baseline', 'target')]
for name, label, profile, hz, churn, extra, window in runs:
    binary, source, substrate = arms[label]
    command = [sys.executable, str(Path(__file__).with_name('load.py')), '--binary', str(binary),
               '--source', str(source), '--substrate', substrate, '--label', name, '--out', str(a.out / name),
               '--profile', profile, '--hz', hz, '--churn-hz', churn,
               '--boids', '200', '--seed', '1', '--warmup', '20', '--window', window, *extra]
    print('START ' + name, flush=True)
    subprocess.run(command, check=True)
    subprocess.run([sys.executable, str(Path(__file__).with_name('analyze.py')), str(a.out / name)],
                   check=True, stdout=subprocess.DEVNULL)
    print('COMPLETE ' + name, flush=True)
