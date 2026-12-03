#!/usr/bin/env python3
"""Summarize the selected eight steady-state runs and the cold starts without hiding pair variance."""
import argparse
import json
from pathlib import Path

import load

# qualify-semengine-alpha11 D5: lower throughput is worse, higher latency or backlog growth is worse.
MEASURES = {'committed_writes_per_s': 'higher', 'accepted_per_s': 'higher', 'backlog_growth_per_s': 'lower',
            'e2e_p50_seconds': 'lower', 'e2e_p99_seconds': 'lower'}


def direction(measure, baseline_runs, target_runs):
    """Both paired ratios and their directions; 'both new worse than both old' only on separated ranges."""
    a = [run[measure] for run in baseline_runs]
    b = [run[measure] for run in target_runs]
    if None in a or None in b:
        return dict(baseline=a, target=b, ratios=None, verdict='unproved: missing observation')
    better = MEASURES[measure]
    worse = (lambda x, y: x < y) if better == 'higher' else (lambda x, y: x > y)
    pair_worse = [worse(y, x) for x, y in zip(a, b)]
    pair_better = [worse(x, y) for x, y in zip(a, b)]
    if all(worse(y, x) for y in b for x in a):
        verdict = 'both new worse than both old (separated)'
    elif all(worse(x, y) for y in b for x in a):
        verdict = 'both new better than both old (separated)'
    elif all(pair_worse):
        verdict = 'both pairs worsened (ranges overlap)'
    elif all(pair_better):
        verdict = 'both pairs improved (ranges overlap)'
    else:
        verdict = 'no repeatable direction'
    return dict(baseline=a, target=b, better=better,
                ratios=[y / x if x else None for x, y in zip(a, b)],
                pair_directions=['worse' if w else 'better' if bt else 'equal' for w, bt in zip(pair_worse, pair_better)],
                verdict=verdict)


def quantile_seconds(value):
    return None if value is None else value['seconds']


def aggregate(root):
    runs, pairs = [], []
    hashes = {}
    by_profile = {}
    for profile in ('stable', 'churn'):
        for ordinal in (1, 2):
            pair = []
            for pin in ('baseline', 'target'):
                name = f'{pin}-{profile}-{ordinal}'
                directory = root / name
                read = lambda file: json.loads((directory / file).read_text())
                summary, checks, manifest = read('summary.json'), read('cross-checks.json'), read('manifest.json')
                ready, activation = read('admitted-readiness.json'), read('load-activation.json')
                if ready['failures'] or activation['http_status'] != 200 or activation['reply']['hz'] != manifest['hz']:
                    raise ValueError('run admission failed: ' + name)
                rows = read('frames.json')
                measured_start = read(next(directory.glob('*-start.json')).name)['at']
                measured_end = read(next(directory.glob('*-end.json')).name)['at']
                populations = [r['population'] for r in rows if measured_start <= r['at'] < measured_end]
                prom_start = load.exposition(next(directory.glob('*-start.prom')).read_text())
                prom_end = load.exposition(next(directory.glob('*-end.prom')).read_text())
                substrate = manifest['substrate']
                record = dict(run=name, substrate=substrate, binary_sha256=manifest['binary_sha256'],
                              image=manifest['image'],
                              elapsed_seconds=summary['elapsed_seconds'],
                              activation=activation, admitted_at=ready['at'],
                              offered_per_s=checks['offered_load']['inferred_offered_entities_per_s'],
                              accepted_per_s=checks['accepted_stream_per_s'],
                              committed_writes_per_s=summary['rates_per_s']['entity_updates'],
                              outstanding_start=summary['backlog_start']['outstanding'],
                              outstanding_end=summary['backlog_end']['outstanding'],
                              ack_pending_start=summary['backlog_start']['ack_pending'],
                              ack_pending_end=summary['backlog_end']['ack_pending'],
                              population_start=summary['population_start'], population_end=summary['population_end'],
                              population_min=min(populations), population_max=max(populations),
                              physics_fps=summary['physics_egress_fps'],
                              frame_max_gap_ms=1000*summary['max_frame_gap_seconds'],
                              missing_nats_ticks=summary['missing_egress_ticks'],
                              snapshot_drops=summary['deltas']['snapshot_offer_drops'],
                              spawned=summary['deltas']['spawn_creates'], culled=summary['deltas']['cull_observations'],
                              e2e_p50=summary['e2e_p50'], e2e_p99=summary['e2e_p99'],
                              e2e_p50_seconds=quantile_seconds(summary['e2e_p50']),
                              e2e_p99_seconds=quantile_seconds(summary['e2e_p99']),
                              backlog_growth_per_s=summary['backlog_growth_per_s'],
                              missing_families=summary['missing_families'],
                              reclaim_failures=summary['deltas']['reclaim_failures'],
                              reclaim_fence_errors=load.delta(prom_start, prom_end, 'boids_lifecycle_reclaim_fence_errors_total'),
                              rule_action_capped=load.delta(prom_start, prom_end, load.family(substrate, 'rule_action_capped_total')),
                              rule_state_records=checks['rule_state_records'],
                              reclaims_pending=checks['reclaims_pending'],
                              applied_sequence_log_lines=checks['applied_sequence_log_lines'],
                              ws_events_in_window=checks['websocket_events_in_window'],
                              ws_connection_ages=checks['websocket_connection_ages'],
                              ws_missing_ticks=checks['websocket_ticks_missing_against_nats_window'],
                              ws_max_gap_seconds=checks['websocket_max_gap_seconds'],
                              ws_max_age_ms=checks['websocket_max_age_ms'],
                              ws_reconnect_seconds=checks['websocket_reconnect_seconds'],
                              warn_error_events=checks['measurement_warn_error_events'],
                              load_start=manifest['load_start'], load_end=summary['load_end'],
                              shutdown=read('shutdown.json'))
                runs.append(record)
                pair.append(record)
                by_profile.setdefault(profile, {}).setdefault(pin, []).append(record)
                if profile == 'stable':
                    hashes[name] = checks['physics_hashes']
            baseline, target = pair
            pairs.append(dict(profile=profile, ordinal=ordinal,
                              target_over_baseline_commit_rate=target['committed_writes_per_s']/baseline['committed_writes_per_s'],
                              target_over_baseline_offered_rate=target['offered_per_s']/baseline['offered_per_s'],
                              interpretation='descriptive only; two repetitions, differing observed demand in churn'))
    common = sorted(set.intersection(*(set(values) for values in hashes.values())), key=int)
    mismatches = [tick for tick in common if len({values[tick] for values in hashes.values()}) != 1]
    directions = {profile: {measure: direction(measure, arms['baseline'], arms['target']) for measure in MEASURES}
                  for profile, arms in by_profile.items()}
    floors = {run['run']: hard_floors(run) for run in runs if run['run'].startswith('target-')}
    return dict(selected_runs=[run['run'] for run in runs], runs=runs, pairs=pairs, directions=directions,
                target_hard_floors=floors, cold_starts=cold_starts(root),
                stable_seeded_hash_comparison=dict(common_ticks=common, mismatches=mismatches,
                                                  per_run_hashes=hashes),
                qualification='steady state is fresh-store post-readiness; cold starts are separate startup evidence')


def hard_floors(run):
    """D5 hard floors on a target run; None means the observation is missing (unproved)."""
    checks = {'physics_fps_at_least_29_5': run['physics_fps'] >= 29.5,
              'zero_missed_nats_ticks': run['missing_nats_ticks'] == 0,
              'websocket_deficit_at_most_15': run['ws_missing_ticks'] <= 15}
    if '-churn-' in run['run']:
        offered = run['offered_per_s']
        checks['committed_within_5pct_of_offered'] = (None if offered is None else
                                                      abs(run['committed_writes_per_s'] - offered) <= 0.05 * offered)
        checks['end_backlog_under_1s_of_offered'] = None if offered is None else run['outstanding_end'] < offered
    return checks


def cold_starts(root):
    rows = []
    for directory in sorted(root.glob('*-coldstart-*')):
        read = lambda file: json.loads((directory / file).read_text())
        summary, statuses, manifest = read('summary.json'), read('end-statuses.json'), read('manifest.json')
        log = (directory / 'semboids.log').read_text().lower()
        end = load.exposition(next(directory.glob('*-end.prom')).read_text())
        gauges = {f'{p}_{g}': load.total(end, load.family(manifest['substrate'], f'{p}_{g}'))
                  for p in ('graph_ingest', 'graph_index') for g in ('bootstrap_complete', 'readiness', 'lag')}
        healthy = all(v.get('state') == 'started' and v.get('healthy') is True for v in statuses.values())
        markers = {m: log.count(m) for m in ('no responders', 'circuit', 'not connected')}
        rows.append(dict(run=directory.name, substrate=manifest['substrate'], healthy_at_end=healthy,
                         end_gauges=gauges, committed_writes_per_s=summary['rates_per_s']['entity_updates'],
                         physics_fps=summary['physics_egress_fps'], log_markers=markers,
                         shutdown=read('shutdown.json'),
                         passed=healthy and gauges['graph_ingest_readiness'] == 1 and gauges['graph_index_readiness'] == 1
                         and gauges['graph_ingest_bootstrap_complete'] == 1 and gauges['graph_index_bootstrap_complete'] == 1
                         and (summary['rates_per_s']['entity_updates'] or 0) > 0 and not any(markers.values())))
    return rows


if __name__ == '__main__':
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('directory', type=Path)
    parser.add_argument('--out', type=Path, required=True)
    args = parser.parse_args()
    args.out.write_text(json.dumps(aggregate(args.directory), indent=2) + '\n')
