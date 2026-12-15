export const lanes = ['sensor', 'controller', 'actuator', 'supervisor'] as const;
export type Lane = typeof lanes[number];
export type Profile = 'baseline' | 'protected' | 'watchdog';
export type Scenario = 'healthy' | 'delayed-reply' | 'delayed-receive' | 'sensor-termination' | 'stale-reading' | 'controller-termination';
export const scenarios: Record<Scenario, string> = {
  healthy: 'Healthy operation',
  'delayed-reply': 'Delayed sensor reply',
  'delayed-receive': 'Delayed sensor receive',
  'sensor-termination': 'Sensor termination',
  'stale-reading': 'Obsolete sensor reading',
  'controller-termination': 'Controller termination',
};
export const profiles: Record<Profile, string> = { baseline: 'Baseline', protected: 'Protected', watchdog: 'Watchdog' };
export function supported(scenario: Scenario): Profile[] {
  switch (scenario) {
    case 'controller-termination': return ['watchdog'];
    case 'delayed-receive':
    case 'sensor-termination':
    case 'stale-reading': return ['protected', 'watchdog'];
    default: return ['baseline', 'protected', 'watchdog'];
  }
}

export interface Target {
  os: string; release: string; arch: string; image_build?: string; qemu_version?: string;
  accelerator?: string; vcpus?: number; memory_mib?: number;
}
export interface TargetStatus { connected: boolean; target?: Target; error?: string }
export interface Manifest {
  schema: number; run_id: string; source: 'fixture' | 'qnx'; scenario: Scenario; profile: Profile;
  target: Target; revision?: string; manual?: boolean;
  config: { deadline_ms: number; run_limit_ms: number; sensor_delay_ms: number; sensor_timeout_ms: number; lease_ms?: number; rearm_check?: boolean };
}
export interface Event {
  seq: number; run_id: string; mono_ns: string; process: Lane; kind: string; pid: number; generation: number;
  request_id?: number; reason?: string; state?: string; moving?: boolean; position_mm?: number;
  reading_seq?: number; reading_generation?: number; sampled_at_ns?: string; lease_deadline_ns?: string;
  target_pid?: number; signal?: number; ipc_error?: string; dropped_events?: number;
}
export interface Metrics {
  request_latency?: { samples: number; min_ns: number; p50_ns: number; p95_ns: number; max_ns: number } | null;
  deadlines?: { observed: number; misses: number; unknown: number } | null;
  fault_to_detection_ns?: number | null; detection_to_stop_ns?: number | null; fault_to_stop_ns?: number | null;
  fault_to_motion_stop_ns?: number | null; watchdog_overrun_ns?: number | null; recovery_ns?: number | null;
}
export interface Report {
  inferred_ipc_wait?: {request_id: number; phase: 'SEND' | 'REPLY'; timer_flag: string; evidence_seq: number[]};
  manifest: Manifest; events: Event[] | null; complete: boolean; missing_events: number; dropped_events?: number | null;
  assertions: { name: string; result: string }[] | null; metrics: Metrics; issues: string[] | null;
}
export interface Snapshot {
  run_id: string; status: 'live' | 'ended'; recorded: boolean; last_seq: number; manual?: boolean;
  events: Event[] | null; manifest?: Manifest; error?: string; trace_error?: string; last_event_written_at?: string; started_at?: string;
}

const preciseFields = new Set(['"mono_ns"', '"sampled_at_ns"', '"lease_deadline_ns"']);
export function parseWire<T>(raw: string): T {
  // Preserve uint64 values before JSON.parse can round them. The string token also consumes escaped quotes inside messages.
  return JSON.parse(raw.replace(/("(?:\\.|[^"\\])*")(?:(\s*:\s*)(\d+)(?=[,}\s]))?/g,
    (token, key: string, separator?: string, digits?: string) =>
      digits && preciseFields.has(key) ? key + separator + '"' + digits + '"' : token)) as T;
}
export function readReport(raw: string): Report {
  const value = parseWire<Report>(raw);
  const manifest = value?.manifest;
  const validManifest = manifest?.schema === 1 && typeof manifest.run_id === 'string' && /^[A-Za-z0-9_-]{1,64}$/.test(manifest.run_id)
    && (manifest.source === 'qnx' || manifest.source === 'fixture')
    && Object.hasOwn(scenarios, manifest.scenario) && Object.hasOwn(profiles, manifest.profile)
    && supported(manifest.scenario).includes(manifest.profile)
    && manifest.config && manifest.target && typeof manifest.target.os === 'string'
    && (manifest.revision == null || typeof manifest.revision === 'string')
    && (manifest.source === 'fixture' || (manifest.target.os === 'QNX' && /^8\.0(?:\.|$)/.test(manifest.target.release) && manifest.target.arch === 'x86_64'));
  if (!validManifest || !value.metrics || typeof value.complete !== 'boolean'
    || !Number.isSafeInteger(value.missing_events) || !Array.isArray(value.events) && value.events !== null
    || !Array.isArray(value.assertions) && value.assertions !== null || !Array.isArray(value.issues) && value.issues !== null
    || (value.assertions ?? []).some(entry => !entry || typeof entry.name !== 'string' || typeof entry.result !== 'string')
    || (value.issues ?? []).some(issue => typeof issue !== 'string')) {
    throw new Error('Choose a FaultLine report exported in JSON format.');
  }
  if ((value.events?.length ?? 0) > 10000) throw new Error('Trace exceeds 10,000 events.');
  const wait = value.inferred_ipc_wait;
  if (wait !== undefined && (!wait || !value.complete || !Number.isSafeInteger(wait.request_id)
    || !['SEND', 'REPLY'].includes(wait.phase) || wait.timer_flag !== '_NTO_TIMEOUT_' + wait.phase
    || !Array.isArray(wait.evidence_seq) || wait.evidence_seq.length !== 4
    || !wait.evidence_seq.every(seq => value.events?.some(e => e?.seq === seq && e?.request_id === wait.request_id)))) {
    throw new Error('Invalid IPC wait evidence.');
  }
  let lastSeq = 0;
  let gap = false;
  for (const event of value.events ?? []) {
    if (!event || event.run_id !== manifest.run_id || !lanes.includes(event.process)
      || !Number.isSafeInteger(event.seq) || event.seq <= lastSeq
      || !Number.isInteger(event.pid) || !Number.isInteger(event.generation)
      || (event.request_id !== undefined && !Number.isInteger(event.request_id))
      || (event.reason !== undefined && typeof event.reason !== 'string')
      || (event.state !== undefined && typeof event.state !== 'string')
      || typeof event.kind !== 'string' || typeof event.mono_ns !== 'string' || !/^\d{1,20}$/.test(event.mono_ns)
      || (event.moving !== undefined && typeof event.moving !== 'boolean')
      || (event.position_mm !== undefined && !Number.isFinite(event.position_mm))) {
      throw new Error('A report event has invalid timing, identity, or state.');
    }
    gap ||= event.seq !== lastSeq + 1;
    lastSeq = event.seq;
  }
  if (value.complete && (gap || value.missing_events !== 0 || value.dropped_events !== 0 || value.issues?.length
    || value.events?.[0]?.kind !== 'run_started' || value.events.at(-1)?.kind !== 'run_ended'
    || value.events.at(-1)?.dropped_events !== 0 || !value.events.some(event => event.kind === 'cleanup_started'))) {
    throw new Error('The completeness flag conflicts with the recorded events.');
  }
  return value;
}

export function mergeEvents(previous: Event[], incoming: Event[]): Event[] {
  if (!incoming.length) return previous;
  const entries = new Map(previous.map(event => [event.seq, event]));
  for (const event of incoming) entries.set(event.seq, event);
  return [...entries.values()];
}
export function chronology(events: Event[]): Event[] {
  return [...events].sort((a, b) => {
    const difference = BigInt(a.mono_ns) - BigInt(b.mono_ns);
    return difference < 0n ? -1 : difference > 0n ? 1 : a.seq - b.seq;
  });
}
export function relativeMS(event: Event, origin: string): number {
  return Number(BigInt(event.mono_ns) - BigInt(origin)) / 1e6;
}
export function label(value: string): string {
  return value.replaceAll('_', ' ').replaceAll('-', ' ').replace(/^./, char => char.toUpperCase());
}
export function milliseconds(ns?: number | null): string {
  return Number.isFinite(ns) ? `${(ns! / 1e6).toFixed(2)} ms` : 'Unavailable';
}
export function motionSample(events: Event[]): Event | undefined {
  return events.findLast(event => event.process === 'actuator' && event.kind === 'actuator_state' && event.moving !== undefined);
}
export function lifecycle(events: Event[], process: Lane): Event | undefined {
  return events.findLast(event => event.process === process && ['process_started', 'process_ready', 'process_exited'].includes(event.kind));
}
export function comparisonKey(report: Report): string | undefined {
  const { scenario, revision, target, config } = report.manifest;
  const environment = [target.os, target.release, target.arch, target.image_build, target.qemu_version, target.accelerator, target.vcpus, target.memory_mib];
  if (!revision || !environment.every(Boolean) || report.manifest.source !== 'qnx' || !report.complete
    || report.dropped_events !== 0 || report.missing_events !== 0 || report.issues?.length
    || !report.assertions?.length || report.assertions.some(assertion => assertion.result !== 'pass')) return;
  // Baseline disables IPC protection. Match it to the nominal deadline experiment.
  const timeout = report.manifest.profile === 'baseline' ? config.deadline_ms : config.sensor_timeout_ms;
  return JSON.stringify([scenario, revision, environment, config.deadline_ms, config.run_limit_ms, config.sensor_delay_ms,
    timeout, Boolean(config.rearm_check), Boolean(report.manifest.manual)]);
}

export async function api<T>(path: string, options?: RequestInit): Promise<T> {
  const response = await fetch(path, options);
  const raw = await response.text();
  if (!response.ok) {
    let message: string | undefined;
    try { message = JSON.parse(raw).error; } catch { /* HTTP status remains available */ }
    throw new Error(message || `Host API returned HTTP ${response.status}.`);
  }
  return parseWire<T>(raw);
}
export function post<T>(path: string, data: object): Promise<T> {
  return api<T>(path, { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(data) });
}
