// Build a portable teaching copy of the same React views. Live controls and
// network transports have no entry point here. Reports come from the Go CLI.
import {execFile} from 'node:child_process';
import {promisify} from 'node:util';
import {mkdtempSync, readFileSync, rmSync, writeFileSync} from 'node:fs';
import {tmpdir} from 'node:os';
import {join} from 'node:path';
import {fileURLToPath} from 'node:url';
import assert from 'node:assert/strict';
import {build} from 'vite';
import tailwindcss from '@tailwindcss/vite';
import react from '@vitejs/plugin-react';

process.chdir(fileURLToPath(new URL('.', import.meta.url)));
const read = path => readFileSync(path, 'utf8');
const input = '../examples/delayed-reply/';
const workspace = mkdtempSync(join(tmpdir(), 'faultline-lab-'));
const reports = {};
try {
  const events = read(input+'events.ndjson').trim().split('\n');
  for (const id of ['delay', 'gap']) {
    const path = join(workspace, id+'.ndjson');
    const filtered = events.filter(line => id === 'delay' || JSON.parse(line).kind !== 'actuator_stop_ack');
    writeFileSync(path, filtered.join('\n')+'\n');
    reports[id] = (await promisify(execFile)('../build/faultline', ['report', '-manifest', input+'manifest.json', '-events', path], {encoding:'utf8'})).stdout;
  }
  reports.lease = read('src/fixture.json');
} finally {
  rmSync(workspace, {recursive:true, force:true});
}
for (const [id, raw] of Object.entries(reports)) {
  const r = JSON.parse(raw);
  assert.equal(r.manifest.source, 'fixture');
  assert.equal(r.complete, id !== 'gap');
  assert.equal(r.missing_events, id === 'gap' ? 1 : 0);
  assert.ok(r.assertions.length && r.assertions.every(a => a.result === (id === 'gap' ? 'unknown' : 'pass')));
}
const {metrics} = JSON.parse(reports.delay);
assert.equal(JSON.parse(reports.delay).inferred_ipc_wait.phase, 'REPLY');
assert.equal(JSON.parse(reports.gap).inferred_ipc_wait, undefined);
assert.equal(metrics.fault_to_detection_ns, 78000000);
assert.equal(metrics.detection_to_stop_ns, 2000000);
assert.equal(metrics.fault_to_motion_stop_ns, null);
assert.equal(JSON.parse(reports.gap).metrics.fault_to_detection_ns, null);

const {output} = await build({
  configFile:false, plugins:[react(), tailwindcss()],
  build:{write:false, cssCodeSplit:false, rollupOptions:{input:'src/lab.tsx', output:{format:'iife'}}},
});
const js = output.find(item => item.type === 'chunk').code;
const css = output.find(item => item.fileName.endsWith('.css')).source;
assert.equal(output.length, 2, 'unexpected external asset');
assert.doesNotMatch(js, /<\/script|\/api\/runs/i);
assert.doesNotMatch(css, /<\/style/i);
const notices = (read('../LICENSE')+'\n'+read('../THIRD_PARTY.md')).replaceAll('<','&lt;');
const data = Object.entries(reports).map(([id,raw]) =>
  '<script type="application/json" id="'+id+'">'+raw.replaceAll('<','\\u003c')+'</script>').join('\n');
const page = `<!doctype html>
<html lang="en"><head><meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<meta http-equiv="Content-Security-Policy" content="default-src 'none'; script-src 'unsafe-inline'; style-src 'unsafe-inline'; img-src data:; base-uri 'none'; form-action 'none'">
<title>FaultLine · QNX IPC trace lab · Synthetic examples</title>
<style>${css}</style></head>
<body><div id="root"></div><noscript>Enable JavaScript to explore the three offline synthetic traces.</noscript>
<details style="margin:0 auto 20px;max-width:1400px;padding:0 14px;font-size:11px;color:#a0aec0">
<summary>Open-source licenses</summary><pre style="white-space:pre-wrap">${notices}</pre></details>
${data}
<script>${js}</script>
</body></html>
`;
writeFileSync('../docs/FaultLine.html', page);
console.log('Wrote docs/FaultLine.html with three offline synthetic reports.');
