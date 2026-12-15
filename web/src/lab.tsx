import { Activity, ArrowLeft, ArrowRight, Download, Route } from 'lucide-react';
import { useState } from 'react';
import { createRoot } from 'react-dom/client';
import { chronology, label, milliseconds, profiles, readReport, relativeMS } from './model';
import type { Event, Report } from './model';
import { Conveyor, Evidence, Inspector, ProcessGraph, Timeline } from './views';
import './styles.css';
import './lab.css';

// Only the three fixed teaching traces are annotated. Never attach a lesson
// to an imported report based on a matching request number or scenario.
type Step = [sequence: number, kind: string, title: string, note: string];
function lesson(id: string, name: string, question: string, steps: Step[]) {
  const raw = document.getElementById(id)!.textContent!;
  const report = readReport(raw);
  const events = chronology(report.events!);
  if (report.manifest.source !== 'fixture' ||
      steps.some(([seq, kind]) => !events.some(event => event.seq === seq && event.kind === kind))) {
    throw new Error('The example and its guide disagree. Rebuild the lab.');
  }
  return { id, name, question, steps, raw, report, events };
}

const lessons = [
  lesson('delay', 'Delayed reply', 'Did the conveyor stop?', [
    [11, 'fault_applied', 'The sensor has the request', 'Request 2 reached the sensor at event 10. The delay begins after receipt, where a QNX MsgSend client can be waiting for a REPLY. Follow the blue cursor.'],
    [12, 'request_timeout', 'Why 78 ms on an 80 ms budget?', 'The call starts at +9 ms. The delay starts at +11 ms. The timeout at +89 ms is 80 ms from the request and 78 ms from injection.'],
    [13, 'stop_request', 'Use a separate connection', 'The controller requests a stop through the actuator connection. Check the sample number on the conveyor. The last observation is still event 8.'],
    [14, 'actuator_stop_ack', 'Is an acknowledgment enough?', 'The actuator has replied. That proves the reply was sent. Which event first reports a stationary belt?'],
    [16, 'actuator_state', 'Here is the stationary sample', 'At +100 ms the belt is stationary. The exact transition time is missing. FaultLine leaves that duration unavailable. Event 15 also records a rejected early rearm.'],
    [21, 'ready_to_rearm', 'Fresh data permits rearming', 'The sensor attempted a late reply at event 17. A new request returned a fresh reading at event 20. The controller is ready, and the belt remains stopped.'],
    [24, 'rearm_accepted', 'The operator authorizes motion', 'Two stationary samples precede the accepted rearm. Look for a new reading and an actuator sample before concluding that movement resumed.'],
    [29, 'actuator_state', 'Motion is observed again', 'Event 27 supplies the next reading. The controller rearms at 28. Only event 29 confirms movement. Try Missing reply to see what a gap does to the verdict.'],
  ]),
  lesson('gap', 'Missing reply', 'What can a broken trace prove?', [
    [13, 'stop_request', 'One event was removed', 'This copy omits actuator_stop_ack. The sequence jumps from 13 to 15. The Go analyzer detects a gap even though the final producer drop count is zero.'],
    [16, 'actuator_state', 'A sample survives the gap', 'The sample says stopped. It cannot replace a missing reply or prove when the belt changed state. Compare the Evidence panel with Delayed reply.'],
    [34, 'run_ended', 'The verdict stays unknown', 'The supervisor closed the run. A clean exit cannot restore missing evidence. Export the JSON to inspect the issues and null metrics.'],
  ]),
  lesson('lease', 'Controller loss', 'Who stops the belt if the controller exits?', [
    [16, 'lease_granted', 'Motion has an expiry time', 'A fresh reading renews permission to move. The simulated actuator owns the expiry deadline. Open Event fields to inspect lease_deadline_ns.'],
    [19, 'process_exited', 'The controller is gone', 'After termination at event 18, the controller exits. The actuator remains alive and the last belt sample still shows motion.'],
    [20, 'actuator_state', 'Motion continues briefly', 'A new actuator sample confirms movement after the controller exited. The next check is whether authorization expires before harness cleanup.'],
    [21, 'watchdog_expired', 'The actuator acts independently', 'The lease expired without a controller stop command. Inspect the next motion sample to check what the actuator reports.'],
    [22, 'actuator_state', 'A stationary belt before cleanup', 'The actuator reports a stationary belt at 621 mm. Supervisor cleanup starts later at event 24. This exercise uses synthetic events throughout.'],
  ]),
];

function Results({report}: {report: Report}) {
  const m = report.metrics;
  const stats = [
    ['Fault → detection', m.fault_to_detection_ns],
    ['Detection → stop reply', m.detection_to_stop_ns],
    ['Fault → motion stop', m.fault_to_motion_stop_ns],
  ] as const;
  return <dl className="lab-metrics">{stats.map(([title, value]) =>
    <div key={title}><dt>{title}</dt><dd>{report.complete ? milliseconds(value) : 'Unavailable'}</dd></div>)}</dl>;
}

function Exercise({lesson}: {lesson: typeof lessons[number]}) {
  const {events, steps, name, report, raw} = lesson;
  const [seq, setSeq] = useState(steps[0][0]);
  const index = events.findIndex(event => event.seq === seq);
  const selected = events[index];
  const visible = events.slice(0, index + 1);
  const origin = events[0].mono_ns;
  const step = steps.findIndex(([id]) => id === seq);
  const back = steps.findLast(([id]) => id < seq);
  const next = steps.find(([id]) => id > seq);
  const pick = (event: Event) => setSeq(event.seq);

  return <main className="workspace lab">
    <div className="page-heading">
      <div><h1>{lesson.question}</h1>
        <div className="run-meta">
          <span className="badge fixture"><span className="dot"/>Synthetic fixture</span>
          <span>{name} / {profiles[report.manifest.profile]}</span>
          <span className={report.complete ? 'good' : 'warn'}>{report.complete ? 'Trace complete' : 'Incomplete · 1 missing event'}</span>
        </div>
      </div>
      <a className="button" href={'data:application/json;charset=utf-8,' + encodeURIComponent(raw)} download={'faultline-fixture-' + lesson.id + '.json'}><Download size={16}/>Export report</a>
    </div>
    <div className="lab-grid">
      <section className="panel guide">
        <div className="panel-title"><h2><Route/>Trace guide</h2>
          <span className="mono small blue">{step < 0 ? 'Event #' + seq : 'Step ' + (step+1) + ' / ' + steps.length}</span></div>
        <div className="lesson-text" aria-live="polite">
          <h3>{step < 0 ? label(selected.kind) : steps[step][2]}</h3>
          <p>{step < 0 ? 'Inspect the event fields or use the arrows below to return to the guided sequence.' : steps[step][3]}</p>
        </div>
        <div className="guide-buttons">
          <button className="button" disabled={!back} onClick={() => back && setSeq(back[0])}><ArrowLeft size={15}/>Back</button>
          <span className="mono small">+{relativeMS(selected, origin).toFixed(1)} ms</span>
          <button className="button primary" onClick={() => setSeq((next ?? steps[0])[0])}>{next ? 'Next step' : 'Restart'}<ArrowRight size={15}/></button>
        </div>
      </section>
      <Conveyor events={visible} stale={false} ended={selected.kind === 'run_ended'}/>
      <div className="lab-summary"><ProcessGraph events={visible}/><Results report={report}/></div>
      <Timeline events={events} origin={origin} end={relativeMS(events.at(-1)!, origin)} cursor={relativeMS(selected, origin)} selected={selected} select={pick}/>
      <Inspector events={selected.request_id ? events : visible} selected={selected} select={pick} origin={origin}/>
      <Evidence report={report} events={events}/>
    </div>
    <footer>Offline replay · Synthetic examples only · Times relative to the first event · Metrics cover the whole report · No target connected</footer>
  </main>;
}

function Lab() {
  const [active, select] = useState(lessons[0]);
  return <>
    <header className="topbar"><div className="topbar-content">
      <div className="brand"><Activity/><span>Fault<span className="brand-light">Line</span></span></div>
      <nav aria-label="Exercises">{lessons.map(item => <button key={item.id} aria-pressed={item === active}
        className={item === active ? 'nav-active' : ''} onClick={() => select(item)}>{item.name}</button>)}</nav>
      <div className="target"><span className="badge warn">Offline lab · QNX 8.0 IPC</span></div>
    </div></header>
    <Exercise key={active.id} lesson={active}/>
  </>;
}
createRoot(document.getElementById('root')!).render(<Lab/>);
