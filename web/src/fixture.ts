import type { Event, Lane, Report } from './model';

const run_id = 'f17e0000000000000000000000000001';
const pids: Record<Lane, number> = { sensor: 84, controller: 85, actuator: 86, supervisor: 80 };
const epoch = 9_007_199_254_740_997n;
const rows: [number, Lane, string, Partial<Event>?][] = [
  [0, 'supervisor', 'run_started'],
  [18, 'sensor', 'process_started'],
  [26, 'sensor', 'process_ready'],
  [32, 'actuator', 'process_started'],
  [40, 'actuator', 'process_ready'],
  [49, 'controller', 'process_started'],
  [54, 'controller', 'process_ready'],
  [80, 'controller', 'sensor_request', {request_id: 1}],
  [91, 'sensor', 'request_received', {request_id: 1}],
  [105, 'controller', 'sensor_reply', {request_id: 1, reading_seq: 1, reading_generation: 1}],
  [118, 'actuator', 'lease_granted', {request_id: 1}],
  [140, 'actuator', 'actuator_state', {moving: true, position_mm: 180}],
  [230, 'controller', 'sensor_request', {request_id: 2}],
  [244, 'sensor', 'request_received', {request_id: 2}],
  [260, 'controller', 'sensor_reply', {request_id: 2, reading_seq: 2, reading_generation: 1}],
  [272, 'actuator', 'lease_granted', {request_id: 2}],
  [320, 'actuator', 'actuator_state', {moving: true, position_mm: 360}],
  [444, 'supervisor', 'controller_terminated', {target_pid: 85, signal: 15}],
  [458, 'controller', 'process_exited'],
  [520, 'actuator', 'actuator_state', {moving: true, position_mm: 552}],
  [622, 'actuator', 'watchdog_expired', {request_id: 2, lease_deadline_ns: String(epoch + 622_000_000n)}],
  [623, 'actuator', 'actuator_state', {moving: false, position_mm: 621}],
  [720, 'actuator', 'actuator_state', {moving: false, position_mm: 621}],
  [930, 'supervisor', 'cleanup_started', {reason: 'completed'}],
  [940, 'sensor', 'process_exited'],
  [957, 'actuator', 'process_exited'],
  [1000, 'supervisor', 'run_ended', {dropped_events: 0}],
];

export const fixture: Report = {
  manifest: {
    schema: 1, source: 'fixture', run_id, scenario: 'controller-termination', profile: 'watchdog',
    target: {os: '', release: '', arch: ''},
    config: {deadline_ms: 150, run_limit_ms: 1000, sensor_delay_ms: 0, sensor_timeout_ms: 150, lease_ms: 350},
  },
  events: rows.map(([ms, process, kind, fields], index) => ({
    run_id, seq: index + 1, mono_ns: String(epoch + BigInt(ms) * 1_000_000n), process, kind,
    pid: pids[process], generation: 1, ...fields,
  })),
  complete: true, missing_events: 0, dropped_events: 0, issues: [],
  assertions: [{name: 'Watchdog stopped actuator after controller exit', result: 'pass'}],
  metrics: {fault_to_motion_stop_ns: 179_000_000, request_latency: {samples: 2, min_ns: 25_000_000, p50_ns: 25_000_000, p95_ns: 30_000_000, max_ns: 30_000_000}},
};
