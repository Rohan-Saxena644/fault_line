# Conveyor evidence format

The Go runner saves a run manifest and newline-delimited events. The offline reader accepts these two files and recomputes the report. This format covers healthy and delayed-reply evidence. Native capture and timing measurements are pending QNX verification.

```sh
cd host
go test ./...
go run ./cmd/faultline report -manifest /path/to/manifest.json -events /path/to/events.ndjson > report.json
```

The JSON report keeps the manifest and events in capture order. It also includes trace integrity, assertions, and measurements. Read `complete` before interpreting timings, and `assertions` to determine the scenario outcome. A report can be complete and still contain a failed assertion. A missing measurement is JSON `null`.

## Interpreting an IPC timeout

The optional `inferred_ipc_wait` field includes a request ID, phase, timer flag and event sequence numbers in target time order. The Linux analyzer uses evidence from the instrumented service. No kernel state was sampled.

| Phase | Required observations for one request | QNX timer flag |
| --- | --- | --- |
| REPLY | Request → receipt → delay by that sensor instance → client timeout | `_NTO_TIMEOUT_REPLY` |
| SEND | Receive paused → request → client timeout → same sensor resumes, with no receipt for the request | `_NTO_TIMEOUT_SEND` |

Incomplete reports, baseline cleanup and insufficient evidence leave the field absent. Both flags belong in the protected call. The one-shot timer starts when armed. See [QNX TimerTimeout](https://www.qnx.com/developers/docs/8.0/com.qnx.doc.neutrino.lib_ref/topic/t/timertimeout.html) and [the inference code](../host/internal/evidence/wait.go).

## Run manifest

The required fields are `schema` (currently `1`), `run_id`, `source` (`qnx` or `fixture`), `scenario` (`healthy` or `delayed-reply`), `profile` (`baseline` or `protected`), `target`, and `config`. Use `fixture` for generated data. A QNX capture identifies `target.os` as `QNX`, its release in `target.release`, and `target.arch` as `x86_64`. Include the image build, QEMU version, accelerator, vCPUs, RAM in MiB, and source `revision` when available.

Timing configuration fields are integer milliseconds. `deadline_ms` is the application deadline used for both profiles. `sensor_timeout_ms` is the kernel timeout budget and is zero for Baseline. `run_limit_ms` is the supervisor's outer limit. `sensor_delay_ms` is zero for Healthy and exceeds the application deadline for Delayed Reply. The first matched comparison is configured with an 80 ms deadline, 2,000 ms delay, and 1,500 ms outer limit. Protected also arms an 80 ms kernel timeout. The separate longer recovery run adds `rearm_check: true` so offline analysis requires the full rearm sequence.

## Event records

Each line carries `run_id`, `seq`, `mono_ns`, `process`, `pid`, `generation`, and `kind`. The target supervisor assigns `seq` in forwarding order, starting at one. `mono_ns` uses the target’s `CLOCK_MONOTONIC` at the point where the event occurred. Different processes may publish out of timestamp order. For display, order by `mono_ns` and use `seq` to break ties. The Linux runner writes its receipt times to `receipts.ndjson` next to the original target rows.

| Process | Event kinds | Additional fields |
| --- | --- | --- |
| Supervisor | `run_started`, `fault_armed`, `rearm_rejected`, `rearm_accepted`, `cleanup_started`, `run_ended` | Rearm decisions carry the recovery `request_id` when known. `cleanup_started` carries `reason`. `run_ended` carries the total `dropped_events`, including zero. |
| All three services | `process_started`, `process_ready`, `process_exited` | Records identify the process instance. |
| Sensor | `request_received`, `fault_applied`, `late_reply` | `request_id` |
| Controller | `sensor_request`, `sensor_reply`, `request_timeout`, `sensor_unavailable`, `stale_rejected`, `stop_request`, `ready_to_rearm`, `rearmed` | `request_id`. Successful replies include `position_mm`, `reading_seq`, and `reading_generation`. |
| Controller | `controller_state` | `state` |
| Actuator | `actuator_stop_ack` | `request_id` |
| Actuator | `actuator_state` | `moving` and `position_mm` |

Request IDs are unique within a run. For recovery events, carry the ID of the request that triggered recovery. An actuator acknowledgment represents the actuator process applying a stop in the simulation. The supervisor emits `cleanup_started` before terminating any run-owned process. Use `harness_timeout` as its reason when the outer limit expires. Other reasons are `completed`, `user_stop`, and `agent_error`.

The reader rejects malformed or oversized records and repeated or decreasing sequence numbers. Gaps, missing lifecycle markers, target-reported drops, and inconsistent request phases mark a trace incomplete. The report preserves the accepted events and leaves its metrics unknown in that case.

## Measurements and assertions

| Measurement | Definition |
| --- | --- |
| Fault to detection | Controller timeout timestamp minus the matching delayed reply injection timestamp after `request_received`. |
| Detection to stop | Actuator stop acknowledgment timestamp minus detection. Requires an intervening controller stop request with the same request ID. |
| Fault to stop | Actuator stop acknowledgment timestamp minus fault injection. |
| Request latency | Controller-observed successful request durations from `sensor_request` to `sensor_reply`. Reports sample count, min, nearest-rank p50 and p95, and max. |
| Deadline misses | Received replies beyond the application deadline, unsuccessful request outcomes, and requests still awaiting a reply when cleanup starts at or after their deadline. Pending requests cut short by cleanup before their deadline count as unknown. |
| Recovery | `ready_to_rearm` minus detection, following an observed actuator stop. This ends at readiness and excludes the operator’s wait to rearm. |

Measurement cutoffs use `cleanup_started`. Each fault duration uses one matching event pair. Values are integer nanoseconds in the target VM. A configured deadline or kernel timeout budget is an input setting.

Healthy requires a successful reply, no observed deadline miss, no fault or stop acknowledgment, and normal cleanup. Baseline Delayed Reply checks that the fault was applied after receipt, the faulted request stayed pending past its deadline, and the harness ended the experiment without an observed application timeout or actuator stop. Protected Delayed Reply requires a timeout followed by a stop request and actuator acknowledgment for the faulted request. QNX captures also require matching child launch and exit records and a motion assertion driven by actuator samples.

The longer Protected rearm check requires an early rejected command, the sensor's late reply record, a fresh reading before readiness, at least 400 ms of observed stopped motion after readiness, an accepted rearm, a newer reading in the same generation, and observed resumed motion. A missing event or a movement sample after the stop acknowledgment and before command acceptance fails the rearm assertion on a complete trace.

For repeated comparisons, `acceptance.json` keeps every attempted case and points to its full report. When invoked through `scripts/accept-qnx.sh`, it also points to `ipc-probe.txt` in the same directory. The transcript preserves the probe build, target identity, and IPC outcomes that preceded deployment. Separate distributions for each case show the number of contributing runs, minimum, nearest-rank p50 and p95, and maximum. Timing distributions use complete passing runs with a measured value. An absent sample set stays `null`.

## Watchdog and extended fault records

`watchdog` adds `lease_ms` to the run configuration. Phase B preserves the earlier record format and adds these event kinds and fields.

| Event | Evidence |
| --- | --- |
| `receive_paused` and `receive_resumed` | Target-clock interval during which the sensor intentionally calls no receive function. The request ID identifies the read expected to time out in SEND. |
| `sensor_terminated` and `controller_terminated` | Supervisor signal to the recorded `target_pid`. The matching `process_exited` record carries the terminating `signal` when a child died by signal. |
| `sensor_unavailable` and `sensor_connected` | Connection failures can carry `ipc_error`. A new connection identifies `reading_generation`. QNX `ESRCH` and `EBADF` are recorded distinctly. |
| `stale_sent` and `stale_rejected` | Correlate the obsolete payload using request ID, reading generation, reading sequence, and original `sampled_at_ns`. |
| `lease_granted` and `lease_rejected` | Actuator acceptance or rejection of a motion authorization. Each grant carries the reading identity, sample time, and absolute `lease_deadline_ns`. |
| `actuator_stopped` and `watchdog_expired` | A transition to stopped due to an application request or lease expiry. Expiry identifies the last lease request and deadline. A subsequent `actuator_state` sample observes the resulting motion. |

`fault_to_motion_stop_ns` measures from the fault to the recorded actuator transition. For a process termination the fault timestamp is sampled just before the supervisor's successful signal call. `watchdog_overrun_ns` is the expiry transition timestamp minus the recorded absolute deadline. The existing `detection_to_stop_ns` and `fault_to_stop_ns` still use the actuator's observed IPC acknowledgment and can be unavailable in watchdog-only stops. This keeps simulated motion, `MsgReply()` completion, and the next actuator sample independently visible.
