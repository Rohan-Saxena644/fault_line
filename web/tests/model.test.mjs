import assert from 'node:assert/strict';
import test from 'node:test';
import { chronology, comparisonKey, mergeEvents, milliseconds, motionSample, parseWire, readReport, relativeMS, supported } from '../src/model.ts';
import { readFileSync } from 'node:fs';
const fixture = readReport(readFileSync(new URL('../src/fixture.json', import.meta.url), 'utf8'));

test('the wire parser preserves adjacent target nanoseconds above the JavaScript safe integer limit', () => {
  const [first, second] = parseWire(String.raw`[
    {"seq":2,"mono_ns":9007199254740998,"reason":"quoted: \"mono_ns\":3","lease_deadline_ns":9007199254741010},
    {"seq":1,"mono_ns":9007199254740997,"sampled_at_ns":9007199254740997}
  ]`);
  assert.equal(first.mono_ns, '9007199254740998');
  assert.equal(first.lease_deadline_ns, '9007199254741010');
  assert.equal(first.reason, 'quoted: "mono_ns":3');
  assert.equal(second.sampled_at_ns, '9007199254740997');
  assert.equal(relativeMS(first, second.mono_ns), 0.000001);
  assert.deepEqual(chronology([first, second]).map(event => event.seq), [1, 2]);
});

test('incremental polling deduplicates events and motion requires an authoritative sample', () => {
  const moving = fixture.events.find(event => event.moving === true);
  const stopped = fixture.events.find(event => event.moving === false);
  const cleanup = fixture.events.find(event => event.kind === 'cleanup_started');
  assert.equal(motionSample([moving, cleanup]).moving, true);
  assert.equal(motionSample(mergeEvents([moving], [moving, stopped])).seq, stopped.seq);
  assert.equal(mergeEvents([moving], [moving]).length, 1);
  assert.equal(motionSample([cleanup]), undefined);
});

test('comparison requires native evidence with a matched environment and resolved assertions', () => {
  assert.equal(comparisonKey(fixture), undefined);
  const native = {
    ...fixture,
    manifest: {
      ...fixture.manifest, source: 'qnx', revision: 'abcdef09', scenario: 'delayed-reply',
      target: {os: 'QNX', release: '8.0.0', arch: 'x86_64', image_build: 'fixture-image', qemu_version: '8.2', accelerator: 'tcg', vcpus: 4, memory_mib: 4096},
    },
  };
  const protectedRun = {...native, manifest: {...native.manifest, profile: 'protected'}};
  assert.ok(comparisonKey(native));
  assert.equal(comparisonKey(native), comparisonKey(protectedRun));
  const changedTimeout = {...native.manifest.config, sensor_timeout_ms: 800};
  assert.notEqual(comparisonKey(native), comparisonKey({...native, manifest: {...native.manifest, config: changedTimeout}}));
  assert.notEqual(comparisonKey(native), comparisonKey({...native, manifest: {...native.manifest, manual: true}}));
  assert.notEqual(comparisonKey(native), comparisonKey({...native, manifest: {...native.manifest, config: {...native.manifest.config, deadline_ms: 90}}}));
  assert.equal(comparisonKey({...native, complete: false}), undefined);
  assert.equal(comparisonKey({...native, assertions: [{name: 'trace', result: 'fail'}]}), undefined);
  assert.equal(milliseconds(null), 'Unavailable');
  assert.equal(milliseconds(0), '0.00 ms');
});

test('import validates event identity and the run picker respects the scenario matrix', () => {
  assert.deepEqual(readReport(JSON.stringify(fixture)), fixture);
  assert.throws(() => readReport(JSON.stringify({...fixture, events: [{...fixture.events[0], run_id: 'wrong'}]})), /invalid timing, identity, or state/);
  assert.throws(() => readReport(JSON.stringify({...fixture, events: [fixture.events[0], fixture.events[0]]})), /invalid timing, identity, or state/);
  assert.deepEqual(supported('controller-termination'), ['watchdog']);
});

test('a missing event, a drop, or incompatible target identity cannot become complete evidence on import', () => {
  const shortened = fixture.events.filter(event => event.seq !== 8);
  assert.throws(() => readReport(JSON.stringify({...fixture, events: shortened})), /completeness/);
  assert.throws(() => readReport(JSON.stringify({...fixture, dropped_events: 1})), /completeness/);
  assert.throws(() => readReport(JSON.stringify({...fixture, manifest: {...fixture.manifest, source: 'qnx'}})), /FaultLine report/);
  assert.equal(readReport(JSON.stringify({...fixture, complete: false, events: shortened, missing_events: 1})).complete, false);
});
