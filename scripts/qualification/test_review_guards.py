"""Behavioral guards for claims and cleanup failures identified in review."""
import copy
from pathlib import Path
import tempfile
import subprocess
import sys
import json
import unittest
from unittest.mock import Mock, patch

import aggregate
import analyze
import load
import operations


def fixture(last=100, outstanding=10):
    return {'name': 'ENTITY', 'created': 'same-stream', 'config': {'subjects': ['entity.>']},
            'state': {'first_seq': 1, 'last_seq': last, 'messages': last},
            'consumer_detail': [{'name': 'graph-ingest-entity-wildcard', 'stream_name': 'ENTITY',
                'created': 'same-consumer', 'config': {'filter_subject': 'entity.>', 'ack_policy': 'explicit',
                    'deliver_policy': 'all', 'max_deliver': -1},
                'num_pending': outstanding, 'num_ack_pending': 0, 'num_redelivered': 0,
                'delivered': {'consumer_seq': last-outstanding, 'stream_seq': last-outstanding}}]}


class ReviewGuards(unittest.TestCase):
    def test_complete_lossless_stream_allows_conservation(self):
        result = analyze.conservation(fixture(), fixture(200, 30), 10)
        self.assertEqual(result['completed_consumer_work_per_s'], 8)
        self.assertEqual(result['ineligible_reasons'], [])

    def test_holes_filter_change_recreated_consumer_and_redelivery_reject_claim(self):
        mutations = [
            lambda s: s['state'].update(messages=199),
            lambda s: s['state'].update(num_deleted=1),
            lambda s: s['consumer_detail'][0]['config'].update(filter_subject='entity.some'),
            lambda s: s['consumer_detail'][0].update(created='new-consumer'),
            lambda s: s['consumer_detail'][0].update(num_redelivered=1),
            lambda s: s['consumer_detail'][0]['config'].update(max_deliver=5),
            lambda s: s['consumer_detail'][0]['delivered'].update(consumer_seq=171),
        ]
        for mutate in mutations:
            with self.subTest(mutate=mutate):
                end = fixture(200, 30)
                mutate(end)
                result = analyze.conservation(fixture(), end, 10)
                self.assertIsNone(result['completed_consumer_work_per_s'])
                self.assertTrue(result['ineligible_reasons'])

    def test_consumer_filter_must_cover_all_offered_subjects_even_if_unchanged(self):
        start, end = fixture(), fixture(200, 30)
        for state in [start, end]:
            state['consumer_detail'][0]['config']['filter_subject'] = 'entity.some'
        self.assertIsNone(analyze.conservation(start, end, 10)['completed_consumer_work_per_s'])

    def test_offered_load_tracks_changing_population_and_flags_missing_frames(self):
        rows = [{'at': tick / 30, 'tick': tick, 'population': 200 + tick // 30}
                for tick in range(1, 61)]
        actual = analyze.offered_from_frames(rows, 0, 2.01, 30, 1)
        self.assertEqual(actual['observed_offered_entities'], 403)
        self.assertEqual(actual['observed_snapshot_offers'], 2)
        missing = analyze.offered_from_frames(rows[:29] + rows[30:], 0, 2.01, 30, 1)
        self.assertIsNone(missing['inferred_offered_entities_per_s'])
        self.assertTrue(missing['ineligible_reasons'])

    def test_websocket_observer_recovers_and_logs_disconnect(self):
        observer = Path(__file__).with_name('websocket.mjs').resolve().as_uri()
        code = """let count=0;let finish;const done=new Promise(r=>finish=r);
        global.WebSocket=class {
          constructor(){count++;queueMicrotask(()=>{this.onopen?.();
            if(count===1)this.onclose({code:1006,reason:'test disconnect'});
            else{this.onmessage({data:JSON.stringify({tick:42,t:1,boids:[]})});finish();}});}
          close(){this.onclose({code:1000,reason:'stop'});}
        };
        await import(MODULE);await done;if(count!==2)throw Error('no reconnect');process.exit(0);
        """.replace('MODULE', json.dumps(observer))
        result = subprocess.run(['node', '--input-type=module', '-e', code],
                                capture_output=True, text=True, timeout=4, check=True)
        self.assertIn('"tick":42', result.stdout)
        self.assertIn('closed 1006 test disconnect', result.stderr)
        self.assertEqual(result.stderr.count('connected'), 2)

    def test_steady_activation_requires_full_public_readiness(self):
        statuses = {name: {'enabled': True, 'state': 'started', 'healthy': True}
                    for name in load.REQUIRED_COMPONENTS}
        substrate = 'semengine'
        for prefix, failures in [(substrate, 0), ('other', 6)]:
            text = 'boids_lifecycle_spawns_total 200\nboids_lifecycle_culls_total 0\n'
            text += 'boids_graph_dial_hz 0\nboids_graph_entities_published_total 0\n'
            for provider in ('graph_ingest', 'graph_index'):
                for suffix, value in [('bootstrap_complete', 1), ('readiness', 1), ('lag', 0)]:
                    text += f'{prefix}_{provider}_{suffix} {value}\n'
            metrics = load.exposition(text)
            queue = {'outstanding': 0}
            # Provider gauges under another namespace are not the substrate's: 2 providers x 3 gauges fail.
            self.assertEqual(len(load.readiness_failures(statuses, metrics, queue, 200, substrate)), failures)
            if failures:
                continue
            for mutate in [lambda s,m,q: s['graph-ingest'].update(state='initialized'),
                           lambda s,m,q: s['graph-index'].update(healthy=False),
                           lambda s,m,q: m.pop(f'{substrate}_graph_index_bootstrap_complete'),
                           lambda s,m,q: m.update({f'{substrate}_graph_ingest_lag': [({}, 3)]}),
                           lambda s,m,q: m.update(boids_lifecycle_spawns_total=[({}, 199)]),
                           lambda s,m,q: m.update(boids_lifecycle_culls_total=[({}, 1)]),
                           lambda s,m,q: q.update(outstanding=1)]:
                ss, mm, qq = copy.deepcopy(statuses), copy.deepcopy(metrics), copy.deepcopy(queue)
                mutate(ss, mm, qq)
                self.assertTrue(load.readiness_failures(ss, mm, qq, 200, substrate))

    def test_semengine_families_read_positive_samples(self):
        # Oracle: SemEngine alpha.11 family names copied from their declarations
        # (docs/migration/semengine-port/README.md, name map), each with a distinct
        # positive sample, so a wrong name reads None and fails.
        literal = {
            'boids_graph_entities_published_total': 11, 'boids_graph_snapshots_published_total': 12,
            'boids_graph_snapshots_dropped_total': 13, 'semengine_datamanager_entities_updated_total': 14,
            'boids_graph_neighbor_clear_failures_total': 15, 'boids_lifecycle_reclaim_failures_total': 16,
            'boids_lifecycle_spawns_total': 17, 'boids_lifecycle_culls_total': 18,
            'semengine_graph_ingest_mutation_rejections_total': 19,
            'semengine_graph_ingest_predicate_contract_rejections_total': 20,
            'semengine_graph_ingest_entity_state_contract_rejections_total': 21,
            'semengine_graph_index_events_processed_total': 22,
            'semengine_websocket_messages_received_total': 23, 'semengine_websocket_messages_sent_total': 24,
            'semengine_websocket_errors_total': 25,
        }
        metrics = load.exposition(''.join(f'{name}{{listener="x"}} {value}\n' for name, value in literal.items()))
        names = load.counters('semengine')
        self.assertEqual(sorted(names.values()), sorted(literal))
        for key, name in names.items():
            self.assertEqual(load.total(metrics, name), literal[name], key)
        self.assertEqual(load.family('semengine', load.POISON), 'semengine_graph_ingest_poisoned_entities')
        self.assertEqual(load.missing_families(metrics, metrics, names.values()), [])
        self.assertEqual(load.missing_families({}, metrics, names.values()), list(names.values()))
        with self.assertRaises(ValueError):
            load.family('other', 'x')

    def test_substrate_must_match_the_binary(self):
        engine = 'path\tgithub.com/c360studio/semboids/cmd/semboids\n\tdep\tgithub.com/c360studio/semengine\tv0.1.0-alpha.11\th1:x=\n'
        ordinary = '\tdep\tgithub.com/nats-io/nats.go\tv1.55.0\th1:y=\n\tdep\tgopkg.in/yaml.v3\tv3.0.1\th1:z=\n'
        retired = f'\tdep\t{load.RETIRED}\tv1.0.0-beta.162\th1:r=\n'
        load.check_substrate('semengine', engine + ordinary)
        for substrate, text in [('semengine', ordinary), ('semengine', 'path\tgithub.com/c360studio/semengine/cmd/x\n'),
                                ('semengine', engine + retired), ('semengine', retired + engine + ordinary),
                                ('semengine', retired), ('other', engine)]:
            with self.assertRaises(RuntimeError, msg=text):
                load.check_substrate(substrate, text)

    def test_retired_substrate_is_the_migrated_module_and_not_selectable(self):
        # Oracle: the shared-pin dependency delta, a different migration record from the one load.py reads,
        # names the module the migration version-changed; the retired module must be that one, not SemEngine.
        delta = json.loads((load.ROOT / 'docs/migration/shared-pin/target/dependency-delta.json').read_text())
        self.assertIn(load.RETIRED, {row['module'] for row in delta['version_changed']})
        self.assertNotIn(load.RETIRED, load.MODULES.values())
        key = load.RETIRED.rsplit('/', 1)[1]
        self.assertNotIn(key, load.MODULES)
        with self.assertRaises(ValueError):
            load.family(key, 'x')
        here = Path(__file__).resolve().parent
        args = ['--binary', 'b', '--source', 's', '--label', 'l', '--out', 'o']
        for script, flags in [('load.py', [*args, '--substrate', key]), ('operations.py', [*args, '--substrate', key]),
                              ('campaign.py', ['--baseline-binary', 'b', '--baseline-source', 's', '--target-binary', 'b',
                                               '--target-source', 's', '--out', 'o', '--baseline-substrate', key])]:
            result = subprocess.run([sys.executable, str(here / script), *flags], capture_output=True, text=True,
                                    timeout=30, cwd=here)
            self.assertEqual(result.returncode, 2, script)
            self.assertIn('invalid choice', result.stderr, script)

    def test_unavailable_rates_are_unproved_and_other_results_survive(self):
        def run(name, committed, offered=410.0, p99=0.3):
            return {'run': name, 'committed_writes_per_s': committed, 'accepted_per_s': 410.0,
                    'backlog_growth_per_s': 0.0, 'e2e_p50_seconds': 0.1, 'e2e_p99_seconds': p99,
                    'e2e_p50_seconds_lower_bound': False, 'e2e_p99_seconds_lower_bound': False,
                    'offered_per_s': offered, 'physics_fps': 30.0, 'missing_nats_ticks': 0,
                    'ws_missing_ticks': 0, 'outstanding_end': 0}
        baseline = [run('baseline-churn-1', 415.0), run('baseline-churn-2', 0.0)]
        target = [run('target-churn-1', None, offered=None), run('target-churn-2', 415.0)]
        committed = aggregate.direction('committed_writes_per_s', baseline, target)
        self.assertEqual(committed['verdict'], 'unproved: missing observation')
        self.assertEqual(committed['ratios'], [None, None])  # missing target; zero baseline
        self.assertEqual(aggregate.direction('accepted_per_s', baseline, target)['verdict'], 'equal in both pairs')
        self.assertEqual(aggregate.direction('e2e_p99_seconds', baseline, target)['ratios'], [1.0, 1.0])
        floors = aggregate.hard_floors(target[0])
        self.assertIsNone(floors['committed_within_5pct_of_offered'])
        self.assertIsNone(floors['end_backlog_under_1s_of_offered'])
        self.assertIs(floors['physics_fps_at_least_29_5'], True)
        self.assertIs(aggregate.hard_floors(target[1])['committed_within_5pct_of_offered'], True)
        self.assertIsNone(aggregate.ratio(0.0, 5.0))
        self.assertIsNone(aggregate.ratio(None, 5.0))
        self.assertEqual(aggregate.ratio(2.0, 3.0), 1.5)

    def test_censored_quantiles_are_unproved_not_equal(self):
        # Two p99s at the top finite bucket (60 s) are lower bounds: B/A 1.0 would read "equal".
        def run(name, bound):
            return {'run': name, 'e2e_p99_seconds': 60.0, 'e2e_p99_seconds_lower_bound': bound}
        censored = aggregate.direction('e2e_p99_seconds', [run('a1', True), run('a2', False)],
                                       [run('b1', False), run('b2', True)])
        self.assertTrue(censored['verdict'].startswith('unproved'))
        self.assertEqual(censored['ratios'], [None, None])
        self.assertEqual(censored['censored_runs'], ['a1', 'b2'])
        # Only pair 1 censored: pair 2 keeps its own ratio (30/60).
        one = aggregate.direction('e2e_p99_seconds', [run('a1', True), run('a2', False)],
                                  [run('b1', False), dict(run('b2', False), e2e_p99_seconds=30.0)])
        self.assertEqual((one['ratios'], one['censored_runs']), ([None, 0.5], ['a1']))
        self.assertTrue(one['verdict'].startswith('unproved'))
        # Review round 2: pair 1 censored at 65 s on both sides plus pair 2 missing must not yield [1.0, None].
        both = aggregate.direction('e2e_p99_seconds',
                                   [dict(run('a1', True), e2e_p99_seconds=65.0), run('a2', False)],
                                   [dict(run('b1', True), e2e_p99_seconds=65.0),
                                    dict(run('b2', False), e2e_p99_seconds=None)])
        self.assertEqual(both['ratios'], [None, None])
        self.assertEqual(both['censored_runs'], ['a1', 'b1'])
        self.assertTrue(both['verdict'].startswith('unproved'))
        self.assertIn('missing observation', both['verdict'])
        exact = aggregate.direction('e2e_p99_seconds', [run('a1', False), run('a2', False)],
                                    [run('b1', False), run('b2', False)])
        self.assertEqual(exact['verdict'], 'equal in both pairs')

    def test_stable_hashes_report_missing_ticks_apart_from_mismatches(self):
        ticks = [str(t) for t in range(300, 1801, 300)]
        same = {t: 'h' + t for t in ticks}
        runs = {name: dict(same) for name in ('baseline-stable-1', 'target-stable-1',
                                              'baseline-stable-2', 'target-stable-2')}
        self.assertEqual(aggregate.stable_hashes(runs)['verdict'], 'identical')
        missing = copy.deepcopy(runs)
        del missing['target-stable-2']['900']
        result = aggregate.stable_hashes(missing)
        self.assertEqual(result['verdict'], 'unproved: missing tick')
        self.assertEqual(result['missing_ticks'], {'target-stable-2': ['900']})
        self.assertEqual(result['mismatches'], [])
        empty = copy.deepcopy(runs)
        empty['baseline-stable-1'] = {}
        self.assertEqual(aggregate.stable_hashes(empty)['missing_ticks'], {'baseline-stable-1': ticks})
        self.assertEqual(aggregate.stable_hashes({k: v for k, v in runs.items() if k != 'target-stable-1'})['verdict'],
                         'unproved: missing tick')
        changed = copy.deepcopy(runs)
        changed['target-stable-1']['1500'] = 'other'
        result = aggregate.stable_hashes(changed)
        self.assertEqual((result['verdict'], result['mismatches'], result['missing_ticks']), ('mismatch', ['1500'], {}))

    def test_warm_restart_judges_the_watermark_not_events(self):
        # Flat watermark with outstanding work while events keep rising: a #765 plateau.
        flat = [{'t': float(t), 'events': 100 + 10 * t, 'indexed': 500, 'target': 520 + t} for t in range(35)]
        result = operations.index_progress_verdict(flat)
        self.assertEqual(result['verdict'], 'plateau with outstanding work')
        self.assertEqual(result['longest_plateau_seconds'], 34.0)
        # Two early advances, then a stall for the rest of the window: still a plateau.
        early = [{'t': float(t), 'indexed': 500 + min(t, 2), 'target': 530} for t in range(35)]
        self.assertEqual(operations.index_progress_verdict(early)['verdict'], 'plateau with outstanding work')
        # A short pause under the threshold, then the watermark keeps up: progress.
        moving = [{'t': float(t), 'indexed': 500 + t - (1 if t == 5 else 0), 'target': 505 + t} for t in range(35)]
        self.assertEqual(operations.index_progress_verdict(moving)['verdict'], 'progress')
        # Caught up and idle: the watermark never moves and nothing is outstanding.
        idle = [{'t': float(t), 'indexed': 500, 'target': 500} for t in range(35)]
        self.assertEqual(operations.index_progress_verdict(idle)['verdict'], 'unproved: watermark did not move')
        missing = [dict(row) for row in moving]
        missing[3].pop('indexed')
        self.assertTrue(operations.index_progress_verdict(missing)['verdict'].startswith('unproved'))

    def test_cleanup_keeps_app_and_broker_cleanup_after_observer_failures(self):
        app = Mock()
        app.poll.return_value = None
        app.returncode = 0
        ws = Mock()
        ws.poll.return_value = None
        ws.wait.side_effect = RuntimeError('observer wait failed')
        frames = Mock(rows=[])
        frames.close.side_effect = RuntimeError('frame close failed')
        with tempfile.TemporaryDirectory() as directory, patch.object(load.subprocess, 'run') as run:
            errors = load.cleanup_resources(Path(directory), 'owned-broker', app, frames, ws, None)
            app.send_signal.assert_called_once()
            app.wait.assert_called_once()
            self.assertTrue(any(call.args[0][:2] == ['docker', 'stop'] for call in run.call_args_list))
            self.assertTrue(any('websocket' in entry for entry in errors))
            self.assertTrue(any('frames-close' in entry for entry in errors))

    def test_live_probe_rejects_stalled_ticks_or_wrong_population(self):
        rows = [{'tick': n, 'population': 30} for n in range(1, 6)]
        operations.validate_live(rows, {'last_seq': 31}, 30, 30)
        for bad in [[{'tick': 1, 'population': 30}] * 5,
                    [{'tick': n, 'population': 29} for n in range(1, 6)]]:
            with self.assertRaises(RuntimeError):
                operations.validate_live(bad, {'last_seq': 31}, 30, 30)
        with self.assertRaises(RuntimeError):
            operations.validate_live(rows, {'last_seq': 30}, 30, 30)


if __name__ == '__main__':
    unittest.main()
