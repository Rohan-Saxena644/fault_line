# When IPC Goes Silent: Building Fault-Tolerant Real-Time Applications on QNX 8.0

A conveyor controller asks a sensor for the next parcel position. The sensor accepts the request and then goes quiet. A supervisor eventually closes the experiment. Did the application itself notice the fault? Did the actuator ever stop?

In this lab you will reconstruct a timeout from a trace, break the trace to see what the evidence can prove, and use a two-process probe to distinguish QNX SEND blocking from REPLY blocking. The last exercise follows recovery all the way to explicit rearm.

**Verification status.** The Linux exercises below were run with a synthetic regression trace. The native exercises describe the expected checks from the included C source and QNX 8.0 reference. First verification with the licensed compiler and guest is pending.

## Try it without installing the SDK

[Download the offline lab](https://github.com/Rohan-Saxena644/fault_line/raw/refs/heads/main/docs/FaultLine.html) and open the saved file in a modern browser. In a checkout, open `docs/FaultLine.html` directly. It contains three synthetic examples and makes no network requests.

1. Open **Delayed reply**. Request 2 is already at the sensor. Before advancing, predict which QNX wait applies. Check the inferred phase and event numbers under **Evidence**.
2. Choose **Next step** until the stop reply at event 14. Read the actuator event number. Advance once more. What changed? The display moves from the last moving sample at 8 to the first stationary sample at 16. We still lack an exact transition timestamp.
3. Choose **Missing reply**. Compare the evidence with the previous trace. Why is a final drop count of zero insufficient? A gap can occur downstream of the producer.
4. Choose **Controller loss**. Advance to event 20. The controller has exited, yet the actuator reports motion. Identify the lease expiry and the first stationary sample before cleanup. Export the JSON to check your answer against events 21, 22 and 24.

## 1. Follow one request on Linux

Start in the FaultLine repository root with Go 1.22 or newer, a shell and AWK. For the browser exercise, also install Node.js 22.18 or newer and npm. The command below builds the analyzer and runs it on the [fixture manifest](../examples/delayed-reply/manifest.json) and [raw events](../examples/delayed-reply/events.ndjson).

```sh
mkdir -p build
(cd host && go build -o ../build/faultline ./cmd/faultline)
lab=examples/delayed-reply
./build/faultline report -manifest "$lab/manifest.json" -events "$lab/events.ndjson" > build/lab.json
head -n 55 build/lab.json
grep '"request_id":2[,}]' "$lab/events.ndjson"
```

Find request 2. Follow its ID across the controller, sensor, and actuator. Each event has a target monotonic timestamp in nanoseconds. Divide differences by 1,000,000 to get milliseconds. The times in this table come entirely from the fixture.

| Event | Fixture time in ms | Interpretation |
| --- | ---: | --- |
| `sensor_request` | 10 | Controller starts its read |
| `request_received` | 11 | Server has accepted the request |
| `fault_applied` | 12 | Server starts the delay |
| `request_timeout` | 90 | Controller observes failure |
| `stop_request` | 91 | Controller requests a stop on another connection |
| `actuator_stop_ack` | 92 | Actuator has delivered its reply |
| `actuator_state` | 101 | Actuator reports stationary motion |

**Calculate first.** How long after injection did the controller detect the fault? Why does the report give a different number from the configured 80 ms IPC budget?

The timeout was observed 90 − 12 = **78 ms** after injection. The request started 2 ms before injection. The acknowledgment arrived another 2 ms after detection. The fixture has a stationary sample and no explicit state-transition event, so `fault_to_motion_stop_ns` is null. The first stationary sample tells us the state at that instant. The precise transition time is unknown.

Run `./build/faultline replay build/lab.json` in a terminal. Enter `11` to inspect injection. Advance with Enter to sequence 14 and read the last actuator sample. It still says **MOVING** because it comes from sequence 8. At sequence 16 the sample changes to **STOPPED**. Enter `s` for the summary and `q` to quit. Both timelines start at the first event, so their displayed offsets are 1 ms smaller than the absolute fixture times above.

For the browser view, run `npm --prefix web ci`, `make workbench`, then `./build/faultline-workbench serve`. Open **http://127.0.0.1:4310**, choose **Recordings → Import report**, and select `build/lab.json`. Check the **Synthetic fixture** badge. Use **Jump to event** to select **Fault applied**, then select **Request timeout** in the request inspector.

## 2. Remove one piece of proof

In the original terminal, keep the source intact and write a copy missing the acknowledgment.

```sh
lab=examples/delayed-reply
awk '!/"kind":"actuator_stop_ack"/' "$lab/events.ndjson" > build/lab-gap.ndjson
./build/faultline report -manifest "$lab/manifest.json" -events build/lab-gap.ndjson > build/lab-gap.json
head -n 46 build/lab-gap.json
```

Check for `complete: false`, one missing event, unknown assertions and null timings. The sequence gap is detectable even though the final drop counter is zero. A collector can lose evidence after the producer emits it. A successful report command means an analysis was produced. Inspect its assertions for the experiment outcome.

## 3. Find the blocking state on QNX

You need QNX SDP 8.0, its x86-64 QEMU Quick Start image, and key-based SSH to the guest. Follow [the setup instructions](qnx-probe.md) and substitute the real guest address below. With a loopback SSH forward, use `guest=qnxuser@127.0.0.1` and `export FAULTLINE_SSH_PORT=2222`.

```sh
source "$HOME/qnx800/qnxsdp-env.sh"
guest=qnxuser@GUEST_IP
qcc -V
bash scripts/probe-qnx.sh "$guest"
```

The wrapper compiles the [client](../target/probe/client.c) and [server](../target/probe/server.c) with `qcc -Vgcc_ntox86_64`, copies them over SSH, and saves a transcript. The server publishes its process and channel IDs. The client uses `ConnectAttach` to get a connection ID. The server uses the receive ID returned by `MsgReceive` to answer that specific call.

Read the transcript by monotonic timestamp. The script prints the two process logs in groups. Use the following predictions to check the [assertion script](../scripts/probe-assert.awk).

| Case | Server action | Required observation |
| --- | --- | --- |
| Healthy | Immediately receive and reply | Input 41 yields reply 42 |
| SEND | Wait 1,600 ms before receiving | Client times out before receive starts and the queue subsequently proves empty |
| REPLY | Receive, then wait 1,600 ms | The receive precedes the client timeout. The late reply returns `ESRCH` |

The probe uses a 400 ms budget in all three cases. Require `PASS healthy`, `PASS send`, and `PASS reply`. If a case fails, keep the logs. Check the server's channel flags, the client call order, and whether the server had already received the message. Stop here until all three checks pass.

## 4. Bound the whole call

In `request()` the client prepares the request, reply buffer, budget, and starting timestamp first. These two operations follow one another directly.

```c
if (TimerTimeout(CLOCK_MONOTONIC, _NTO_TIMEOUT_SEND | _NTO_TIMEOUT_REPLY,
                 NULL, &budget_ns, NULL) == -1) {
    perror("TimerTimeout(SEND|REPLY)");
    return EXIT_FAILURE;
}
long status = MsgSend(coid, &input, sizeof(input), &reply, sizeof(reply));
int send_error = errno;
```

The SEND flag covers waiting for a receiver. The REPLY flag covers waiting for an answer after receipt. The timeout is one-shot. An intervening kernel call can consume it, so put logging and timestamp reads outside this pair. Test `status == -1` before interpreting the saved error. [QNX TimerTimeout reference](https://www.qnx.com/developers/docs/8.0/com.qnx.doc.neutrino.lib_ref/topic/t/timertimeout.html)

**Why can the client leave while the server sleeps?** This disposable read uses `ChannelCreate(_NTO_CHF_DISCONNECT)` with `_NTO_CHF_UNBLOCK` clear. The client can leave REPLY blocking when its budget expires. A later reply can fail with `ESRCH`. A channel with `_NTO_CHF_UNBLOCK` set routes the cancellation request to the server as a pulse. That design needs a responsive cancellation path and a server reply or error to release the client. A sleeping single-threaded server can defer that work. [QNX channel flags](https://www.qnx.com/developers/docs/8.0/com.qnx.doc.neutrino.lib_ref/topic/c/channelcreate.html) · [QNX MsgReply errors](https://www.qnx.com/developers/docs/8.0/com.qnx.doc.neutrino.lib_ref/topic/m/msgreply.html)

Read the zero-receive-ID branch in `serve()`. It handles a disconnect pulse by detaching its server connection ID. The client detaches its own connection after the call. For an operation with external effects, a client timeout alone cannot tell you whether the server applied the operation. Correlate effects with request IDs before retrying.

## 5. Verify recovery on the target

Run the full suite after the probe passes. The wrapper repeats the probe before deployment. Add the [actual VM settings](campaigns.md) for comparisons.

```sh
bash scripts/accept-qnx.sh "$guest" -repeat 1
```

Open the sibling `acceptance.html` at the printed report path. For each row use the run ID to find its `events.ndjson`. The application experiment uses a separate 80 ms budget. The supervisor ends the short runs at 1,500 ms while the delayed sensor reply is still pending.

1. **Baseline.** Find the fault and subsequent moving sample. Confirm the pending request crosses the deadline. Identify the supervisor's `harness_timeout` cleanup.
2. **Protected.** Follow the same request ID through timeout, stop request and actuator acknowledgment. In [the controller](../target/conveyor/services.c), locate `stop_actuator()` and check which connection it uses. A delayed sensor read must leave the separate actuator connection usable.
3. **Protected rearm.** The longer run gives the sensor time to finish. Find a rejected early rearm, the late reply, a new reading, and `ready_to_rearm`. The host waits for at least 400 target-clock ms of stopped hold after readiness before its next explicit command. Check for acceptance, a newer reading, `rearmed`, and a moving sample.

**Completion check.** Identify the first event that proves motion after rearm. It is the actuator's `actuator_state` with `moving: true`. A queued command and a successful sensor connection each describe a different step. Use the [instrumentation example](instrumentation.md) to carry this observation into your own service.
