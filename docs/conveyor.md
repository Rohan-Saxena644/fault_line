# Conveyor and runner

The native build and acceptance tests require the QNX guest described in the [probe guide](qnx-probe.md). Healthy and Delayed Reply are the core runs. Watchdog, Delayed Receive, Sensor Termination, Stale Reading, and Controller Termination are available in Phase B source and await native verification.

```text
Linux host                              QNX 8.0 guest
Go CLI or loopback HTTP API ── SSH ──── Target supervisor
          │                                    │ starts, controls, reaps
          ▼                              ┌─────┴──────┐
Manifest, raw events,              Sensor ◄──── Controller ────► Actuator
receipt times, report                  MsgSend/Reply     MsgSend/Reply
```

The sensor produces a synthetic position, an obstruction field, and an increasing reading sequence. The controller polls it every 100 ms after each call, checks validity, and controls the independent actuator channel. The actuator owns simulated motion and position and emits samples on its own clock. The target supervisor runs as a single-threaded process and forks the three conveyor roles. It exchanges fixed-size events with them through a nonblocking pipe, counts drops, and reaps its own children before ending the trace. [QNX process creation](https://www.qnx.com/developers/docs/8.0/com.qnx.doc.neutrino.prog/topic/process_PROCCREATION.html), [QNX pipe writes](https://qnx.com/developers/docs/8.0/com.qnx.doc.neutrino.lib_ref/topic/w/write.html)

The sensor delays one reply after `MsgReceive`. Both service channels use `_NTO_CHF_DISCONNECT` and handle `_PULSE_CODE_DISCONNECT` with `ConnectDetach`. The sensor leaves `_NTO_CHF_UNBLOCK` clear so the client’s monotonic `TimerTimeout` can expire during both SEND and REPLY. The controller requests a stop over its separate actuator connection with at most three 60 ms call attempts. A post-stop sensor reading must carry the expected generation and a newer sequence. A manual request can rearm once the controller is ready and confirms another valid reading. [QNX channel flags](https://qnx.com/developers/docs/8.0/com.qnx.doc.neutrino.lib_ref/topic/c/channelcreate.html), [QNX TimerTimeout](https://qnx.com/developers/docs/8.0/com.qnx.doc.neutrino.lib_ref/topic/t/timertimeout.html)

## Default acceptance cases

| Case | Trigger and settings | Required evidence |
| --- | --- | --- |
| Healthy · Protected | Sensor delay disabled, 80 ms kernel timeout, 1,500 ms outer limit. | Valid replies, no deadline misses, observed motion, and supervisor cleanup with reason `completed`. |
| Delayed Reply · Baseline | Arm after the third valid reply. The sensor delays 2,000 ms, the application deadline is 80 ms, and the outer limit is 1,500 ms. Sensor IPC timeout is disabled. | Sensor receipt and fault, an outstanding request beyond the deadline, observed continued motion, and `harness_timeout` cleanup. |
| Delayed Reply · Protected | Same trigger, delay, deadline, and outer limit as Baseline. An 80 ms kernel timeout is enabled. | Sensor receipt and fault, controller timeout, actuator stop request and acknowledgment, and observed stopped motion before cleanup. |
| Delayed Reply · Protected rearm | Same fault and timeout. The outer limit is 5,000 ms. The harness sends `rearm` once after the stop acknowledgment and again after the actuator has stayed stopped for at least 400 target-clock ms after readiness. | Rejection of the early command, a late reply rejected by the kernel, fresh data, a stopped hold after readiness, acceptance of the new command, a newer confirming reading, and observed motion. |

Each run tracks the PIDs and generation of all three child processes. `run_ended` follows their reaping and reports trace drops. The default comparison window ends before the delayed reply is released. A longer protected experiment can exercise readiness and manual rearm.

```sh
build/faultline run -ssh qnxuser@127.0.0.1 -port 2222 \
  -scenario delayed-reply -profile protected -manual -limit-ms 15000
```

Type `delay` after startup, `rearm` after `ready_to_rearm`, or `stop` to end the run. The target also enforces the outer limit. Use another terminal to follow the newest run’s `events.ndjson` during manual experiments. `Ctrl+C` asks the supervisor to stop, then bounds the host wait. Use `-image`, `-qemu`, `-accelerator`, `-vcpus`, and `-memory-mib` to record the actual VM configuration in the manifest.

Each run writes `manifest.json`, `events.ndjson`, `receipts.ndjson`, and `report.json` under `runs/`. The default `accept` suite runs Healthy, the requested number of matched Baseline and Protected pairs, then the rearm check. The aggregate `acceptance.json` records each attempted case, its run directory, assertion outcomes, and both passing-only and all-complete measurements. The HTML report uses the latter. Reports from captured runs retain transport and capture issues. Regenerating a report from the manifest and raw trace applies the offline analysis to those two inputs. [Evidence format](evidence-format.md) · [Campaign guide](campaigns.md)

## Phase B · Independent actuator watchdog

The `watchdog` profile retains Protected sensor checks and adds a 350 ms default motion lease. Each accepted move or renewal carries a fresh sensor generation, sequence, and sample timestamp. The actuator derives the absolute deadline from the original `CLOCK_MONOTONIC` sample. It waits with `TimerTimeout` and `MsgReceive` until the earlier of its sample interval and lease deadline, and checks the clock again before processing each queued request. Expiration stops the simulated belt and latches the actuator. Renewal cannot clear that latch. Explicit rearm requires a newer reading sampled after the latch. [QNX TimerTimeout](https://www.qnx.com/developers/docs/8.0/com.qnx.doc.neutrino.lib_ref/topic/t/timertimeout.html)

| Additional case | Trigger and expected proof |
| --- | --- |
| Watchdog Healthy and Delayed Reply | Exercise the same Healthy and Protected settings with leases enabled. Healthy requires motion and a lease with no expiration. Delayed Reply requires the controller's timeout and stop acknowledgment. |
| Watchdog with blocked controller | Keep the 2,000 ms sensor delay and use an 800 ms sensor IPC timeout, longer than the 350 ms lease. Require watchdog expiry and a stopped actuator sample while the controller still awaits the reply. |
| Delayed Receive · Protected | The sensor pauses 700 ms before accepting its fourth request. Require timeout before it resumes receiving, with no receipt of the timed-out request. |
| Sensor Termination · Protected | Terminate the run-owned sensor after receiving the armed read. Require the request's connection failure, an actuator stop, a new generation after a 300 ms restart delay, fresh data, and explicit rearm. |
| Stale Reading · Watchdog | Restart the sensor and replay its last successfully delivered pre-fault reading under the current request ID. Require the old payload to match the earlier trace, be rejected, and be followed by a new-generation reading and explicit rearm. |
| Controller Termination · Watchdog | Terminate the run-owned controller after a lease renewal. Preserve the actuator and sensor until the 2,200 ms outer cutoff. Require observed controller exit, a matching lease expiry, and a stationary actuator before supervisor cleanup. |

The extended scenarios inject automatically. The host drives the rearm check through the same `rearm` command used during manual experiments. The actuator emits `actuator_stopped` when an application request changes motion, `actuator_stop_ack` after the native reply succeeds, and `actuator_state` for subsequent motion samples. `watchdog_expired` records the independent transition. The harness cleanup marker remains separate.

```sh
bash scripts/accept-qnx.sh qnxuser@GUEST_IP -phase-b -repeat 5
```

The wrapper runs the native probe and the core suite first. `-phase-b` adds one run per extended case after the core suite passes. For an individual experiment after deploying, run `build/faultline run -ssh qnxuser@GUEST_IP -scenario controller-termination -profile watchdog`. Timing is reported as an observation of the configured QEMU guest.

## Local HTTP API

```sh
build/faultline serve -ssh qnxuser@127.0.0.1 -port 2222
```

The default listener is `127.0.0.1:4310`. The API serves one active experiment at a time. Use the [embedded browser workbench](workbench.md) for operator controls and replay.

| Method and path | Description |
| --- | --- |
| `GET /api/target` | Current SSH connectivity and target identity. |
| `POST /api/runs` | Start with JSON fields `scenario`, `profile`, and optional `manual`, `limit_ms`, `delay_ms`, and `lease_ms`. Returns a run ID. |
| `POST /api/runs/{id}/commands` | Queue `delay`, `rearm`, or `stop` as `action` with a positive integer `command_id`. Repeating the same command ID and action returns the existing acceptance. The target event stream shows effects. |
| `GET /api/runs/{id}?after=0` | Retrieve live or recorded events after a sequence number, with the original target timestamps and the most recent host trace write time. |
| `GET /api/runs` | List manifests recorded by the server or separate CLI runs in the same output directory. |
| `GET /api/runs/active` | Identify a current run after a browser reload. |
| `GET /api/campaigns` | List HTML reports under the output root, newest first. |
| `GET /api/campaigns/{suite}/report` | Download a single campaign's HTML report. |
| `GET /api/runs/{id}/export` | Download `report.json`, including trace integrity, assertions, and measurements. |

The target protocol uses a noninteractive SSH session. The agent accepts `identify` for target identity and `run ID TIMEOUT_MS DELAY_MS LIMIT_MS auto|manual [SCENARIO LEASE_MS]` to start. Run stdout contains NDJSON and stdin receives one ASCII command per line. Commands stay available while a sensor reply is delayed because the supervisor handles stdin independently. EOF triggers supervisor cleanup. The runner opens no agent port in the guest. Use the documented QEMU SSH forwarding on a private development VM. [QNX setup and probe](qnx-probe.md)
