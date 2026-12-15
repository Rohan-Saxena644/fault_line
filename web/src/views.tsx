import { Activity, ArrowRight, Box, CircuitBoard, Cpu, Eye, Gauge, Layers, Radio, ShieldCheck, Terminal, Timer, TriangleAlert } from 'lucide-react';
import { useId } from 'react';
import { comparisonKey, label, lanes, lifecycle, milliseconds, motionSample, profiles, relativeMS, scenarios } from './model';
import type { Event, Lane, Manifest, Profile, Report } from './model';

const icons = { sensor: Radio, controller: Cpu, actuator: Gauge, supervisor: CircuitBoard };
const emphasis = new Set(['fault_applied', 'request_timeout', 'sensor_unavailable', 'controller_terminated', 'sensor_terminated', 'stale_rejected', 'actuator_stopped', 'watchdog_expired', 'rearm_rejected']);
const subtle = new Set(['actuator_state', 'sensor_request', 'request_received', 'sensor_reply', 'process_started']);

export function Conveyor({events, stale, ended}: {events: Event[]; stale: boolean; ended: boolean}) {
  const sample = motionSample(events);
  const moving = sample?.moving;
  const position = sample?.position_mm;
  const x = position === undefined ? 0 : 126 + (position % 2000) * 0.21;
  const id = useId();
  return <section className="panel conveyor">
    <div className="panel-title"><h2><Box/>Conveyor</h2>
      <span className={`badge ${stale ? 'warn' : moving === true ? 'good' : moving === false ? 'warn' : ''}`}>
        <span className="dot"/>{stale ? 'Telemetry stale' : moving === true ? ended ? 'Last observed moving' : 'Moving' : moving === false ? ended ? 'Last observed stopped' : 'Stopped' : 'Awaiting actuator'}
      </span>
    </div>
    <div className="conveyor-stage">
      <svg viewBox="0 0 680 184" role="img" aria-label={position === undefined ? 'Conveyor schematic without a position sample' : `Conveyor at ${position} millimeters, ${moving ? 'moving' : 'stopped'}`}>
        <defs>
          <pattern id={id+'grid'} width="20" height="20" patternUnits="userSpaceOnUse"><path d="M 20 0 H0 V20" fill="none" stroke="#2f415466" strokeWidth="1"/></pattern>
          <linearGradient id={id+'roller'} x2="100%" y2="0%"><stop stopColor="#263444"/><stop offset=".45" stopColor="#485769"/><stop offset="1" stopColor="#1b2634"/></linearGradient>
          <linearGradient id={id+'parcel'} x2="100%" y2="100%"><stop stopColor="#37699a"/><stop offset="1" stopColor="#203851"/></linearGradient>
        </defs>
        <rect x="0" y="0" width="680" height="184" fill={`url(#${id}grid)`}/>
        <path d="M55 92H625" stroke="#365269" strokeWidth="1" strokeDasharray="4 7"/>
        <path d="M615 85l10 7-10 7" fill="none" stroke="#7193b1" strokeWidth="2"/>
        <rect x="90" y="46" width="500" height="92" rx="8" fill="#111b26" stroke="#425267" strokeWidth="2"/>
        {Array.from({length: 24}, (_, i) => <rect key={i} x={99 + i * 20} y="57" width="12" height="70" rx="3" fill={`url(#${id}roller)`} stroke="#101923"/>)}
        <path d="M97 52H584M97 132H584" stroke="#637085" strokeWidth="2"/>
        <path d="M180 44V24h-57m409 116v20h46" fill="none" stroke="#46637d"/>
        <circle cx="180" cy="53" r="4" fill="#74b6f0"/><circle cx="532" cy="130" r="4" fill="#74b6f0"/>
        <text x="92" y="28" textAnchor="end">SENSOR</text><text x="585" y="164">DRIVE</text>
        {position !== undefined && <g className="parcel" style={{transform: `translateX(${x}px)`}}>
          <rect x="-34" y="67" width="72" height="58" rx="7" fill="#080f17" opacity=".72"/>
          <rect x="-36" y="62" width="72" height="58" rx="6" fill={`url(#${id}parcel)`} stroke={moving ? '#78bcff' : '#d8a456'} strokeWidth="1.4"/>
          <path d="M-32 74h63M-32 108h63M0 64v54" stroke="#9fbee0" opacity=".35"/>
          <path d="M9 82h16v15H9z" fill="#c1d6ec" opacity=".83"/>
          <path d="M12 85v8m3-8v8m3-8v8m3-8v8" stroke="#354b66"/>
        </g>}
      </svg>
    </div>
    <div className="conveyor-foot"><span><Activity size={15}/> {stale ? 'Last observed position' : 'Actuator position'}</span>
      <strong>{position === undefined ? 'Unavailable' : `${position} mm`}</strong>
      <span className="conveyor-source">{sample ? `Event #${sample.seq}` : 'No actuator sample'}</span>
    </div>
  </section>;
}
export function ProcessGraph({events}: {events: Event[]}) {
  const roles = ['sensor', 'controller', 'actuator'] as const;
  return <section className="panel process-panel">
    <div className="panel-title"><h2><Layers/>Processes</h2><span className="muted small">Native IPC roles</span></div>
    <div className="processes">
      {roles.map((role, index) => {
        const Icon = icons[role];
        const event = lifecycle(events, role);
        const state = role === 'controller' && event?.kind === 'process_ready' ?
          events.findLast(item => item.process === role && item.pid === event.pid && item.generation === event.generation && item.state)?.state : undefined;
        const status = state ? label(state) : event?.kind === 'process_ready' ? 'Ready' : event?.kind === 'process_exited' ? 'Exited' : event ? 'Starting' : 'Unobserved';
        return <div className="process-link" key={role}>
          {index > 0 && <ArrowRight className="link-arrow" aria-hidden="true"/>}
          <div className="process"><Icon aria-hidden="true" className={role}/><div><strong>{label(role)}</strong>
            <div className="process-detail">{event ? `PID ${event.pid} · gen ${event.generation}` : 'Awaiting lifecycle'}</div>
          </div><span className={`process-status ${status === 'Exited' || status === 'Faulted' ? 'warn-text' : ''}`}>{status}</span></div>
        </div>;
      })}
    </div>
  </section>;
}
export function Timeline({events, origin, end, cursor, selected, select}: {
  events: Event[]; origin: string; end: number; cursor: number; selected?: Event; select: (event: Event) => void;
}) {
  const range = Math.max(end, 1);
  return <section className="panel timeline">
    <div className="panel-title"><h2><Timer/>IPC timeline</h2><span className="muted small">Target monotonic clock</span></div>
    {events.length === 0 ? <p className="empty">Events appear here when the host receives telemetry.</p> :
      <div className="time-grid">
        <div className="time-axis">{[0, 1, 2, 3, 4].map(index => <span key={index}>{Math.round(range * index / 4)} ms</span>)}</div>
        {lanes.map(lane => {
          const Icon = icons[lane];
          const markers = events.filter(event => event.process === lane);
          return <div className="lane" key={lane}>
            <span className={`lane-label ${lane}`}><Icon size={15}/>{label(lane)}</span>
            <div className="lane-track">
              <span className="cursor-line" style={{left: `${100 * cursor / range}%`}}/>
              {markers.map(event => {
                const time = relativeMS(event, origin);
                return <button key={event.seq} className={`marker ${lane} ${emphasis.has(event.kind) ? 'marker-fault' : ''} ${subtle.has(event.kind) ? 'marker-small' : ''} ${selected?.seq === event.seq ? 'marker-selected' : ''} ${time > cursor + 0.05 ? 'marker-future' : ''}`}
                  aria-label={`${label(event.kind)}, ${time.toFixed(2)} milliseconds`} aria-pressed={selected?.seq === event.seq}
                  title={`${label(event.kind)} · ${time.toFixed(2)} ms`} style={{left: `${100 * time / range}%`}} onClick={() => select(event)}/>;
              })}
            </div>
          </div>;
        })}
        <div className="legend items-center">
          <span><i className="legend-dot"/>IPC and process events</span><span><i className="legend-dot is-fault"/>Fault or stop</span>
          <select className="event-picker" aria-label="Jump to event" value="" onChange={change => {
            const event = events.find(item => item.seq === Number(change.target.value));
            if (event) select(event);
          }}>
            <option value="" disabled>Jump to event</option>
            {events.map(event => <option key={event.seq} value={event.seq}>
              #{event.seq} · {label(event.kind)} · {relativeMS(event, origin).toFixed(2)} ms
            </option>)}
          </select>
        </div>
      </div>}
  </section>;
}
export function Inspector({events, selected, origin, select}: {events: Event[]; selected?: Event; origin: string; select: (event: Event) => void}) {
  const activity = selected?.request_id ? events.filter(event => event.request_id === selected.request_id) : events.slice(-8).reverse();
  return <section className="panel inspector">
    <div className="panel-title"><h2><Eye/>Request inspector</h2>{selected?.request_id ? <span className="badge">Request #{selected.request_id}</span> : null}</div>
    {selected ? <><div className="selected-event"><span className={`event-process ${selected.process}`}>{label(selected.process)} · PID {selected.pid} · gen {selected.generation}</span>
      <strong>{label(selected.kind)}</strong>
      <span className="mono">+{relativeMS(selected, origin).toFixed(2)} ms · event #{selected.seq}</span>
      {selected.reason && <span className="muted small">{label(selected.reason)}</span>}
      <details><summary>Event fields</summary><pre>{JSON.stringify(selected, null, 2)}</pre></details>
    </div><ol className="request-events">
      {activity.map(event => <li key={event.seq}><button className={selected.seq === event.seq ? 'chosen' : ''} onClick={() => select(event)}>
        <span className={`dot ${event.process}`}/><span>{label(event.kind)}</span><time>{relativeMS(event, origin).toFixed(1)} ms</time>
      </button></li>)}
    </ol></> : <p className="empty">Select a timeline event to inspect it.</p>}
  </section>;
}
export function Evidence({report, events, error, traceError}: {report?: Report; events: Event[]; error?: string; traceError?: string}) {
  const pending = !report && !error && !traceError;
  const complete = report?.complete && !traceError;
  const status = pending ? 'Awaiting final report' : complete ? 'Trace complete' : 'Trace incomplete';
  return <section className="panel evidence">
    <div className="panel-title"><h2><ShieldCheck/>Evidence</h2><span className={`badge ${complete ? 'good' : pending ? '' : 'warn'}`}><span className="dot"/>{status}</span></div>
    <div className="evidence-body">
      <div className="evidence-chips">
        <span>Events <b>{events.length}</b></span>
        <span>Missing <b>{report ? report.missing_events : 'Unknown'}</b></span>
        <span>Dropped <b>{report?.dropped_events ?? 'Unknown'}</b></span>
      </div>
      {complete && report?.inferred_ipc_wait && <div className="notice">
        <strong>Request #{report.inferred_ipc_wait.request_id} · Inferred {report.inferred_ipc_wait.phase} wait</strong>
        <p className="small">Events {report.inferred_ipc_wait.evidence_seq.join(' → ')} · <code>{report.inferred_ipc_wait.timer_flag}</code></p>
        <p className="small muted">Inferred from application events. Kernel state was not sampled.</p>
      </div>}
      {complete && report && <dl className="run-metrics">
        <div><dt>IPC timeout budget</dt><dd>{report.manifest.config.sensor_timeout_ms ? `${report.manifest.config.sensor_timeout_ms} ms` : 'Disabled'}</dd></div>
        <div><dt>Fault to detection</dt><dd>{milliseconds(report.metrics.fault_to_detection_ns)}</dd></div>
        <div><dt>Fault to stop reply</dt><dd>{milliseconds(report.metrics.fault_to_stop_ns)}</dd></div>
        <div><dt>Fault to motion stop</dt><dd>{milliseconds(report.metrics.fault_to_motion_stop_ns)}</dd></div>
        <div><dt>Recovery readiness</dt><dd>{milliseconds(report.metrics.recovery_ns)}</dd></div>
      </dl>}
      {(error || traceError || !!report?.issues?.length) && <ul className="issues">{[error, traceError, ...(report?.issues ?? [])].filter(Boolean).map((item, index) => <li key={index}><TriangleAlert size={14}/>{item}</li>)}</ul>}
      {report?.assertions?.length ? <ul className="assertions">{report.assertions.map((assertion, index) => <li key={index}>
        <span>{label(assertion.name)}</span><b className={`badge ${assertion.result === 'pass' && complete ? 'good' : 'warn'}`}>{label(assertion.result)}</b>
      </li>)}</ul> : <p className="muted small">Acceptance assertions are evaluated when the run ends.</p>}
    </div>
  </section>;
}

export type Recording = { manifest: Manifest; key: string; report?: Report; raw?: string };
export function Recordings({records, open, blocked}: {records: Recording[]; open: (recording: Recording) => void; blocked: boolean}) {
  const ordered = [...records].sort((a, b) => Number(b.manifest.source === 'qnx') - Number(a.manifest.source === 'qnx'));
  return <section className="panel wide-panel">
    <div className="panel-title"><h2><Layers/>Run library</h2><span className="small muted">{records.length} available</span></div>
    <div className="table-scroll"><table><thead><tr><th>Experiment</th><th>Profile</th><th>Evidence source</th><th>Run ID</th><th><span className="sr-only">Action</span></th></tr></thead>
      <tbody>{ordered.map(record => { const m = record.manifest; return <tr key={record.key}>
        <td>{scenarios[m.scenario]}</td><td>{profiles[m.profile]}</td><td>{m.source === 'qnx' ? record.raw ? 'Imported QNX report' : 'Recorded QNX' : 'Synthetic fixture'}</td>
        <td className="mono" title={m.run_id}>{m.run_id.slice(0, 12)}</td><td><button className="button" disabled={blocked} onClick={() => open(record)}>Open <ArrowRight size={14}/></button></td>
      </tr>; })}</tbody></table></div>
  </section>;
}

export function Comparison({candidates, reports, busy, load}: {candidates: Recording[]; reports: Report[]; busy: boolean; load: () => void}) {
  const sets = new Map<string, Map<Profile, Report>>();
  const ordered = [...reports].sort((a, b) => a.manifest.run_id.localeCompare(b.manifest.run_id));
  for (const report of ordered) {
    const key = comparisonKey(report);
    if (!key) continue;
    const group = sets.get(key) ?? new Map<Profile, Report>();
    if (!group.has(report.manifest.profile)) group.set(report.manifest.profile, report);
    sets.set(key, group);
  }
  const groups = [...sets.entries()].filter(([,group]) => group.size > 1);
  return <section className="panel wide-panel">
    <div className="panel-title"><h2><Activity/>Measured comparison</h2>
      <button className="button" disabled={!candidates.length || busy} onClick={load}>{busy ? 'Loading…' : 'Load QNX reports'}</button></div>
    <p className="comparison-caption">Matches passing QNX runs by scenario, timing settings, revision, and QEMU environment. Each column uses the first matching run ID in alphabetical order.</p>
    {!groups.length && <div className="empty compare-empty"><Terminal/><strong>No matched native runs</strong>
      <span>Capture or import completed QNX runs with different profiles and the same documented environment.</span>
    </div>}
    {groups.map(([key, group]) => {
      const manifest = group.values().next().value!.manifest;
      const columns = Object.keys(profiles) as Profile[];
      return <div className="comparison-group" key={key}>
        <h3>{scenarios[manifest.scenario]}</h3>
        <p className="muted small">{manifest.target.os} {manifest.target.release} · {manifest.target.arch} · rev {manifest.revision?.slice(0,12)} · deadline {manifest.config.deadline_ms} ms</p>
        <div className="table-scroll"><table><thead><tr><th>Observation</th>{columns.map(profile => <th key={profile}>{profiles[profile]}</th>)}</tr></thead>
          <tbody>
            <tr><th>Run ID</th>{columns.map(profile => <td className="mono" key={profile}>{group.get(profile)?.manifest.run_id.slice(0, 12) ?? 'Unavailable'}</td>)}</tr>
            <tr><th>Request samples</th>{columns.map(profile => <td key={profile}>{group.get(profile)?.metrics.request_latency?.samples ?? 'Unavailable'}</td>)}</tr>
            <tr><th>Request latency p95</th>{columns.map(profile => <td key={profile}>{milliseconds(group.get(profile)?.metrics.request_latency?.p95_ns)}</td>)}</tr>
            <tr><th>Deadline misses / observed</th>{columns.map(profile => { const deadlines = group.get(profile)?.metrics.deadlines; return <td key={profile}>{deadlines ? `${deadlines.misses} / ${deadlines.observed} · ${deadlines.unknown} unknown` : 'Unavailable'}</td>; })}</tr>
            {([['Fault to detection', 'fault_to_detection_ns'], ['Detection to stop acknowledgment', 'detection_to_stop_ns'], ['Fault to observed motion stop', 'fault_to_motion_stop_ns'], ['Recovery readiness', 'recovery_ns']] as const).map(([name, metric]) =>
              <tr key={metric}><th>{name}</th>{columns.map(profile => <td key={profile}>{milliseconds(group.get(profile)?.metrics[metric])}</td>)}</tr>)}
          </tbody></table></div>
      </div>;
    })}
  </section>;
}
