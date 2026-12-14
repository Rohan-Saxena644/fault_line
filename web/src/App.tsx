import { Activity, Cable, Download, FileUp, GitCompareArrows, Layers, Pause, Play, RefreshCw, RotateCcw, Square, Zap } from 'lucide-react';
import { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import type { ChangeEvent } from 'react';
import fixtureRaw from './fixture.json?raw';
import { api, chronology, label, mergeEvents, post, profiles, readReport, relativeMS, scenarios, supported } from './model';
import type { Event, Manifest, Profile, Report, Scenario, Snapshot, TargetStatus } from './model';
import { Comparison, Conveyor, Evidence, Inspector, ProcessGraph, Recordings, Timeline } from './views';
import type { Recording } from './views';

type Page = 'workbench' | 'recordings' | 'compare';
type Action = 'delay' | 'stop' | 'rearm';
const actions: Record<Action, string> = {delay: 'Inject delay', stop: 'Stop run', rearm: 'Rearm'};
const tabs = {workbench: {name: 'Workbench', icon: Activity}, recordings: {name: 'Recordings', icon: Layers}, compare: {name: 'Compare', icon: GitCompareArrows}};
const fixture = readReport(fixtureRaw);
const fixtureRecord = {key: 'fixture', manifest: fixture.manifest, report: fixture};
const fixtureStop = fixture.events!.find(event => event.kind === 'actuator_state' && event.moving === false)!;
const pathFor = (id: string) => `/api/runs/${encodeURIComponent(id)}`;
const reason = (error: unknown) => error instanceof Error ? error.message : String(error);

export default function App() {
  const [page, setPage] = useState<Page>('workbench');
  const [scenario, setScenario] = useState<Scenario>('delayed-reply');
  const [profile, setProfile] = useState<Profile>('protected');
  const [manual, setManual] = useState(false);
  const [target, setTarget] = useState<TargetStatus>();
  const [checking, setChecking] = useState(false);
  const [records, setRecords] = useState<Manifest[]>([]);
  const [campaigns, setCampaigns] = useState<{name: string; updated: string}[]>([]);
  const [libraryError, setLibraryError] = useState(false);
  const [imports, setImports] = useState<Recording[]>([]);
  const [active, setActive] = useState<string>();
  const [viewID, setViewID] = useState<string>();
  const [snapshot, setSnapshot] = useState<Snapshot>();
  const [runEvents, setRunEvents] = useState<Event[]>([]);
  const [report, setReport] = useState<Report | undefined>(fixture);
  const [exportRaw, setExportRaw] = useState<string>();
  const [pollError, setPollError] = useState<string>();
  const [feedback, setFeedback] = useState<string>();
  const [feedbackError, setFeedbackError] = useState(false);
  const [pending, setPending] = useState<string>();
  const [compared, setCompared] = useState<Report[]>([]);
  const [comparing, setComparing] = useState(false);
  const [cursor, setCursor] = useState<number | null>(relativeMS(fixtureStop, fixture.events![0].mono_ns));
  const [selectedSeq, setSelectedSeq] = useState<number | undefined>(fixtureStop.seq);
  const [playing, setPlaying] = useState(false);
  const [verifiedAt, setVerifiedAt] = useState(0);
  const [clock, setClock] = useState(Date.now);
  const [command, setCommand] = useState<{action: Action; after: number; id: number; queued: boolean}>();
  const file = useRef<HTMLInputElement>(null);

  const notify = (message: string, error = false) => {
    setFeedback(message);
    setFeedbackError(error);
  };
  const refreshTarget = useCallback(async () => {
    setChecking(true);
    try {
      setTarget(await api<TargetStatus>('/api/target', {signal: AbortSignal.timeout(9000)}));
      setVerifiedAt(Date.now());
    } catch (error) {
      setTarget({connected: false, error: reason(error)});
    } finally {
      setChecking(false);
    }
  }, []);
  const refreshRecords = useCallback(async () => {
    const [runs, files] = await Promise.allSettled([
      api<Manifest[]>('/api/runs'), api<{name: string; updated: string}[]>('/api/campaigns'),
    ]);
    if (runs.status === 'fulfilled') setRecords(runs.value ?? []);
    if (files.status === 'fulfilled') setCampaigns(files.value ?? []);
    setLibraryError(runs.status === 'rejected' || files.status === 'rejected');
  }, []);
  useEffect(() => {
    void refreshTarget();
    void refreshRecords();
    const abort = new AbortController();
    void api<{run_id: string}>('/api/runs/active', {signal: abort.signal}).then(({run_id}) => {
      if (!run_id || abort.signal.aborted) return;
      setActive(run_id);
      setViewID(run_id);
      setReport(undefined);
      setCursor(null);
      setSelectedSeq(undefined);
    }).catch(() => { /* Stored fixtures and local imports remain usable. */ });
    const timer = window.setInterval(() => setClock(Date.now()), 500);
    return () => { abort.abort(); window.clearInterval(timer); };
  }, [refreshRecords, refreshTarget]);
  useEffect(() => {
    if (!viewID) return;
    const abort = new AbortController();
    let after = 0;
    let timer: number | undefined;
    let ended = false;
    async function retrieve() {
      try {
        if (!ended) {
          const value = await api<Snapshot>(`${pathFor(viewID!)}?after=${after}`, {signal: AbortSignal.any([abort.signal, AbortSignal.timeout(3000)])});
          if (abort.signal.aborted) return;
          setSnapshot(value);
          if (value.status === 'live' && value.manifest) {
            setScenario(value.manifest.scenario);
            setProfile(value.manifest.profile);
            setManual(!!value.manual);
          }
          setPollError(undefined);
          setRunEvents(events => mergeEvents(events, value.events ?? []));
          after = value.last_seq;
          ended = value.status === 'ended';
        }
        if (ended) {
          setActive(id => id === viewID ? undefined : id);
          const value = await api<Report>(`${pathFor(viewID!)}/export`, {signal: abort.signal});
          if (abort.signal.aborted) return;
          setReport(value);
          setPollError(undefined);
          void refreshRecords();
          return;
        }
      } catch (error) {
        if (abort.signal.aborted) return;
        setPollError(reason(error));
        if (ended) {
          void refreshRecords();
          return;
        }
      }
      timer = window.setTimeout(() => void retrieve(), 220);
    }
    void retrieve();
    return () => { abort.abort(); window.clearTimeout(timer); };
  }, [viewID, refreshRecords]);

  const manifest = report?.manifest ?? snapshot?.manifest;
  const events = useMemo(() => chronology(report?.events ?? runEvents), [report, runEvents]);
  const origin = events[0]?.mono_ns ?? '0';
  const duration = events.length ? relativeMS(events[events.length - 1], origin) : 0;
  const live = !!active && active === viewID;
  const lastTelemetry = snapshot?.last_event_written_at ?? snapshot?.started_at;
  const stale = live && (!!pollError || !!snapshot?.trace_error || (!!lastTelemetry && clock - Date.parse(lastTelemetry) > 1500));
  const targetStale = !!target?.connected && clock - verifiedAt > 30_000;
  const current = live ? duration : Math.min(cursor ?? duration, duration);
  const visible = useMemo(() => events.filter(event => relativeMS(event, origin) <= current), [events, current, origin]);
  const selected = visible.find(event => event.seq === selectedSeq) ?? visible[visible.length - 1];
  const controller = visible.findLast(event => event.process === 'controller' && (event.state || event.kind === 'ready_to_rearm' || event.kind === 'process_exited' || event.kind === 'rearmed'));
  const canRearm = !stale && (controller?.state === 'ready-to-rearm' || controller?.kind === 'ready_to_rearm');
  const completed = !!report || snapshot?.status === 'ended';

  useEffect(() => {
    if (!playing) return;
    let frame = 0;
    let previous = performance.now();
    let elapsed = cursor ?? 0;
    const step = (time: number) => {
      elapsed = Math.min(duration, elapsed + time - previous);
      previous = time;
      setCursor(elapsed);
      if (elapsed < duration) frame = window.requestAnimationFrame(step);
      else setPlaying(false);
    };
    frame = window.requestAnimationFrame(step);
    return () => window.cancelAnimationFrame(frame);
    // The cursor is initialized when playback starts. Each frame advances its own clock.
  }, [playing, duration]);

  function resetView() {
    setRunEvents([]);
    setReport(undefined);
    setSnapshot(undefined);
    setExportRaw(undefined);
    setPollError(undefined);
    setSelectedSeq(undefined);
    setCursor(null);
    setPlaying(false);
    setCommand(undefined);
    setPage('workbench');
  }
  function open(recording: Recording) {
    if (viewID === recording.manifest.run_id && !recording.report && report) {
      setPage('workbench');
      return;
    }
    resetView();
    if (!recording.report) setViewID(recording.manifest.run_id);
    else {
      setViewID(undefined);
      setReport(recording.report);
      setExportRaw(recording.raw);
      if (recording.key === 'fixture') {
        setSelectedSeq(fixtureStop.seq);
        setCursor(relativeMS(fixtureStop, fixture.events![0].mono_ns));
      }
    }
    setFeedback(undefined);
  }

  async function start() {
    setPending('run');
    notify('Starting the QNX experiment…');
    try {
      const result = await post<{run_id: string}>('/api/runs', {scenario, profile, manual: manual && scenario === 'delayed-reply', ...(manual && scenario === 'delayed-reply' ? {limit_ms: 30_000} : {})});
      resetView();
      setViewID(result.run_id);
      setActive(result.run_id);
      setFeedback(undefined);
    } catch (error) {
      notify(reason(error), true);
    } finally {
      setPending(undefined);
    }
  }

  async function send(action: Action) {
    if (!active) return;
    const retry = command?.action === action && !command.queued;
    const id = retry ? command.id : crypto.getRandomValues(new Uint32Array(1))[0] || 1;
    const after = retry ? command.after : snapshot?.last_seq ?? 0;
    setPending(action);
    setCommand({action, after, id, queued: false});
    setFeedback(undefined);
    try {
      await post(`${pathFor(active)}/commands`, {command_id: id, action});
      setCommand({action, after, id, queued: true});
    } catch (error) {
      notify(reason(error), true);
    } finally {
      setPending(undefined);
    }
  }

  function pick(event: Event) {
    setSelectedSeq(event.seq);
    if (!live) {
      setPlaying(false);
      setCursor(relativeMS(event, origin));
    }
  }

  async function importReport(change: ChangeEvent<HTMLInputElement>) {
    const input = change.target.files?.[0];
    change.target.value = '';
    if (!input) return;
    try {
      if (input.size > 48 * 1024 * 1024) throw new Error('Reports must be smaller than 48 MiB.');
      const raw = await input.text();
      const record = readReport(raw);
      const entry = {key: `import-${record.manifest.run_id}`, manifest: record.manifest, report: record, raw};
      setImports(previous => [...previous.filter(item => item.key !== entry.key), entry]);
      open(entry);
    } catch (error) {
      notify(reason(error), true);
    }
  }

  function exportReport() {
    if (!report) return;
    if (viewID) {
      window.location.assign(`${pathFor(viewID)}/export`);
      return;
    }
    const url = URL.createObjectURL(new Blob([exportRaw ?? fixtureRaw], {type: 'application/json'}));
    const link = document.createElement('a');
    link.href = url;
    link.download = `faultline-${manifest?.source}-${manifest?.run_id}.json`;
    link.click();
    window.setTimeout(() => URL.revokeObjectURL(url), 1000);
  }

  const recordings: Recording[] = [...records.map(item => ({key: item.run_id, manifest: item})), ...imports, fixtureRecord];
  const candidates = recordings.filter(item => item.manifest.source === 'qnx');
  async function loadComparisons() {
    setComparing(true);
    setFeedback(undefined);
    const values: Report[] = [];
    let failures = 0;
    // Keep report reads sequential to bound the work on the host.
    for (const record of candidates) {
      try {
        const value = record.report ?? await api<Report>(`${pathFor(record.manifest.run_id)}/export`);
        values.push({...value, events: null});
      } catch { failures++; }
    }
    setCompared(values);
    if (failures) notify(`Could not read ${failures} QNX report${failures === 1 ? '' : 's'}.`, true);
    setComparing(false);
  }

  const source = live ? stale ? 'Stale telemetry' : manifest ? 'Live QNX run' : 'Connecting to target'
    : manifest?.source === 'fixture' ? 'Synthetic fixture' : manifest?.source === 'qnx' ? exportRaw ? 'Imported QNX report' : 'Recorded QNX' : completed ? 'Run ended' : 'Loading recording';
  const targetLabel = checking ? 'Checking target' : targetStale ? 'Target check expired' : target?.connected ? `${target.target?.os} ${target.target?.release} · ${target.target?.arch}` : 'Target disconnected';
  const observed = command && events.find(event => event.seq > command.after && (
    command.action === 'delay' && event.kind === 'fault_armed' ||
    command.action === 'stop' && event.kind === 'cleanup_started' && event.reason === 'user_stop' ||
    command.action === 'rearm' && ['rearm_accepted', 'rearm_rejected'].includes(event.kind)));
  const commandStatus = command?.queued ? observed ? label(observed.kind) : completed ? 'Run ended before the command was observed.' : `${actions[command.action]} queued. Awaiting target event.` : undefined;

  return <>
    <header className="topbar">
      <div className="topbar-content">
        <button className="brand" onClick={() => setPage('workbench')} aria-label="FaultLine workbench"><Activity/><span>Fault<span className="brand-light">Line</span></span></button>
        <nav aria-label="Workbench views">{(Object.keys(tabs) as Page[]).map(tab => {
          const Icon = tabs[tab].icon;
          return <button key={tab} className={page === tab ? 'nav-active' : ''} aria-current={page === tab ? 'page' : undefined} onClick={() => { setPage(tab); if (tab !== 'workbench') void refreshRecords(); }}><Icon/>{tabs[tab].name}</button>;
        })}</nav>
        <div className="target">
          <span title={target?.error ?? targetLabel} className={`badge ${target?.connected && !targetStale ? 'good' : 'warn'}`}><Cable/>{targetLabel}</span>
          <button className="icon-button" title="Check target connection" aria-label="Check target connection" onClick={() => void refreshTarget()} disabled={checking || !!active}><RefreshCw size={16}/></button>
        </div>
      </div>
    </header>
    <main className="workspace">
      <input ref={file} type="file" accept=".json,application/json" className="sr-only" tabIndex={-1} onChange={event => void importReport(event)}/>
      {page === 'workbench' ? <>
        <div className="page-heading">
          <div><h1>Conveyor workbench</h1>
            <div className="run-meta"><span className={`badge ${stale ? 'warn' : live ? 'good' : manifest?.source === 'fixture' ? 'fixture' : 'blue'}`}><span className="dot"/>{source}</span>
              {manifest && <span>{scenarios[manifest.scenario]} <span className="separator">/</span> {profiles[manifest.profile]}</span>}
              {manifest && <code className="small" title={manifest.run_id}>{manifest.run_id.slice(0, 12)}</code>}
            </div>
          </div>
          <button className="button" disabled={!report} onClick={exportReport}><Download size={16}/> Export report</button>
        </div>
        {pollError && <div role="status" className="notice warn">{stale ? 'Telemetry unavailable. Showing the last observed state.' : 'Report or recording unavailable.'} {pollError}</div>}
        <div className="workbench-grid">
          <div className="main-stack">
            <Conveyor events={visible} stale={stale} ended={visible.some(event => event.kind === 'run_ended')}/>
            <ProcessGraph events={visible}/>
            <Timeline events={events} origin={origin} end={duration} cursor={current} selected={selected} select={pick}/>
            {!live && events.length > 0 && <div className="panel playback">
              <button className="icon-button" aria-label={playing ? 'Pause playback' : 'Play recording'} onClick={() => {
                if (playing) setPlaying(false);
                else { if (current >= duration) setCursor(0); setSelectedSeq(undefined); setPlaying(true); }
              }}>{playing ? <Pause size={17}/> : <Play size={17}/>}</button>
              <input aria-label="Recording position" type="range" min="0" max={Math.max(duration, 1)} step="any" value={current} onChange={event => {
                setPlaying(false); setSelectedSeq(undefined); setCursor(Number(event.target.value));
              }}/>
              <span className="mono">{current.toFixed(1)} / {duration.toFixed(1)} ms</span>
            </div>}
            <Evidence report={report} events={events} error={snapshot?.error} traceError={snapshot?.trace_error ?? (completed ? pollError : undefined)}/>
          </div>
          <aside className="side-stack">
            <section className="panel controls">
              <div className="panel-title"><h2><Zap/>Experiment</h2><span className="muted small">{live ? 'Run active' : 'Run configuration'}</span></div>
              <div className="control-body">
                <label htmlFor="scenario">Scenario</label>
                <select id="scenario" value={scenario} disabled={!!active || !!pending} onChange={event => {
                  const next = event.target.value as Scenario;
                  setScenario(next);
                  const allowed = supported(next);
                  if (!allowed.includes(profile)) setProfile(allowed[0]);
                  if (next !== 'delayed-reply') setManual(false);
                }}>{Object.entries(scenarios).map(([id, name]) => <option key={id} value={id}>{name}</option>)}</select>
                <label htmlFor="profile">Protection profile</label>
                <select id="profile" value={profile} disabled={!!active || !!pending} onChange={event => setProfile(event.target.value as Profile)}>
                  {supported(scenario).map(item => <option key={item} value={item}>{profiles[item]}</option>)}
                </select>
                {scenario === 'delayed-reply' && <label className="check-label"><input type="checkbox" checked={manual} disabled={!!active || !!pending} onChange={event => setManual(event.target.checked)}/> Trigger delay manually</label>}
                <button className="button primary run-button" disabled={!target?.connected || targetStale || !!active || !!pending || checking} onClick={() => void start()}><Play size={15}/>{pending === 'run' ? 'Starting…' : 'Run experiment'}</button>
                <div className="command-buttons">
                  <button className="button" disabled={!live || !snapshot?.manual || manifest?.scenario !== 'delayed-reply' || !!pending || (command?.action === 'delay' && command.queued) || events.some(event => event.kind === 'fault_armed')} onClick={() => void send('delay')}><Zap size={14}/> Inject delay</button>
                  <button className="button" disabled={!live || !!pending || (command?.action === 'stop' && command.queued)} onClick={() => void send('stop')}><Square size={13}/> Stop run</button>
                  <button className="button" disabled={!live || !canRearm || !!pending || (command?.action === 'rearm' && command.queued && !observed)} onClick={() => void send('rearm')}><RotateCcw size={14}/> Rearm</button>
                </div>
                {active && !live && <button className="button run-button" onClick={() => {resetView(); setViewID(active);}}>Return to live run</button>}
                {!target?.connected && !live && <p className="muted small">Connect a QNX target to start experiments.</p>}
                {(feedback || commandStatus) && <p role="status" className={`notice ${feedbackError || observed?.kind === 'rearm_rejected' ? 'warn' : ''}`}>{feedback || commandStatus}</p>}
              </div>
            </section>
            <Inspector events={selected?.request_id ? events : visible} origin={origin} selected={selected} select={pick}/>
          </aside>
        </div>
      </> : <>
        <div className="page-heading"><div><h1>{page === 'recordings' ? 'Recorded experiments' : 'Compare profiles'}</h1>
          <p>{page === 'recordings' ? 'Replay captured runs on their original timeline.' : 'Compare measurements from documented QNX runs.'}</p></div>
          <button className="button" disabled={!!active || !!pending} onClick={() => file.current?.click()}><FileUp size={16}/> Import report</button>
        </div>
        {feedback && <div className={`notice ${feedbackError ? 'warn' : ''}`} role="status">{feedback}</div>}
        {active && <p className="notice">The live run remains open in Workbench.</p>}
        {libraryError && <p role="status" className="notice warn">The host library could not be refreshed. Local imports remain available.</p>}
        {campaigns.length > 0 && <section className="panel mb-4">
          <div className="panel-title"><h2><Layers/>Campaign reports</h2></div>
          <ul className="max-h-48 overflow-auto divide-y divide-slate-700">
            {campaigns.map(({name, updated}) => <li className="flex flex-wrap items-center justify-between gap-3 px-4 py-3" key={name}>
              <span>{name} <time className="muted small ml-2">{new Date(updated).toLocaleString()}</time></span>
              <a className="button" href={`/api/campaigns/${encodeURIComponent(name)}/report`} download><Download size={14}/>Download HTML</a>
            </li>)}
          </ul>
        </section>}
        {page === 'recordings' ? <Recordings records={recordings} open={open} blocked={!!active || !!pending}/> : <Comparison candidates={candidates} reports={compared} busy={comparing} load={() => void loadComparisons()}/>}
      </>}
      <footer>FaultLine <span>·</span> QNX resilience workbench</footer>
    </main>
  </>;
}
