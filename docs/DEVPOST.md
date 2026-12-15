# FaultLine

**Category** — Developer Tooling & Host Tools

**Tagline** — Trace a delayed QNX request from the first missed deadline to the actuator's response and the decision to rearm.

## Try it in under a minute

Download `docs/FaultLine.html` from the public repository and open it locally. Choose **Next step** to follow request 2. Compare **Delayed reply** with **Missing reply** and check the evidence when one event disappears. The offline lab uses the same React views and Go-generated reports as the workbench. Its three guided cases use synthetic data. The video shows the Linux CLI.

## Inspiration

A controller asks where the next parcel is. The sensor accepts the request and goes quiet. The test harness eventually shuts everything down. A log showing that all processes exited tells us very little about what happened to the belt while the controller waited. We wanted a developer to be able to answer that question from a single trace.

## What it does

FaultLine is a Linux workbench for testing software that targets QNX 8.0. Its example models a warehouse conveyor with separate sensor, controller and actuator processes. The host analyzes a request across process boundaries, tracks the actuator's last reported motion, and separates an application stop from the end of an experiment.

The included offline exercise lets reviewers reproduce a protected delayed reply from a synthetic trace. Remove the stop acknowledgment and the analyzer exposes the missing event, marks conclusions unknown and withholds timings. The browser offers a four-lane timeline, correlated request inspection, report export and recorded playback.

## How it uses QNX

The Linux analyzer in `host/internal/evidence/wait.go` correlates the controller and sensor events to infer which QNX MsgSend wait a timeout is consistent with. In the delayed-reply exercise, events 9 through 12 show a request, receipt, delay and timeout. The host identifies the REPLY path and its timer flag. A SEND inference requires a matching receive pause across the call. Missing evidence suppresses the diagnosis. These are application-level inferences.

The two-process probe in `target/probe/client.c` and `target/probe/server.c` is designed to distinguish a client waiting for the server to receive a message from one waiting for its reply. The client arms both QNX blocking states immediately before `MsgSend`. The server's channel flags allow this disposable read to time out while a reply is pending.

In `target/conveyor/services.c`, a controller sends stop requests over a separate actuator connection. The Watchdog implementation in `target/conveyor/lease.c` derives motion authorization from a fresh sensor sample. The target supervisor in `target/conveyor/agent.c` manages its own children and reports their events to the host. The build selects the QNX x86-64 compiler variant. The source map and current verification status are in `docs/qnx-evidence.md`.

## How we built it

C handles the target processes. Go runs the host CLI, SSH transport, event validation, analysis, local HTTP server and file storage. React and TypeScript render the conveyor and timeline. The campaign runner saves an attempt before target contact, then replaces the pending record with its outcome. Its HTML report includes observations from complete traces even when an assertion fails.

## Challenges

A client can time out after the server has accepted the request. The server's channel flags determine whether the kernel releases the client or asks the server to handle cancellation. We made both blocking states explicit in the probe. A second challenge was preserving nanosecond timestamps beyond JavaScript's safe integer range. The browser subtracts timestamps with integer precision before converting a duration for display.

## Accomplishments

We built the Linux workbench and verified the analyzer, campaign planner, embedded assets, portable lease policy and failure reporting with host tests. We reproduced the bundled playback through the Go evidence engine and tested that a failed observation stays visible in the campaign distribution. We also exercised the missing-target path, which retained an incomplete attempt with no timing values.

## What we learned

A timeout budget, a fault-to-detection duration and a motion-stop observation answer different questions. In the synthetic exercise, the fault begins after the request starts. The acknowledgment has a timestamp, but the exact actuator transition is missing. Keeping these distinctions visible makes a report easier to challenge and reproduce.

## Current limits and next steps

The licensed QNX SDP and QEMU guest were unavailable in the development workspace. Native compilation, guest behavior and QNX latency samples remain unverified. The next step is to run the three IPC probes and matched experiments on QNX 8.0, retain the guest configuration and raw traces, and demonstrate the actuator's response to controller loss.

## Technologies

C11, QNX SDP 8.0 target APIs, QEMU x86-64 target configuration, Go, OpenSSH, React, TypeScript, Vite, Tailwind CSS, SVG and NDJSON.

## Reproduction

Start with the Linux analyzer commands in `README.md`. To reproduce the host demo, run `./build/faultline replay build/lab.json` and enter `11` to inspect the delayed request. The demo uses two synthetic traces. You can also import the report in the browser under Recordings. Follow `docs/CODELAB.md` for the trace exercise and native probe procedure. The native acceptance entry point is `scripts/accept-qnx.sh`.
