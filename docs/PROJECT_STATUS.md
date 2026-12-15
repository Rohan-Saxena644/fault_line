# FaultLine project status

## December 15, 2026 · Offline lab and QNX timeout diagnosis

The [standalone lab](FaultLine.html) contains 16 guided steps across three synthetic cases. A DOM test checked navigation, JSON downloads, motion samples and incomplete evidence with no network calls. The Go analyzer now [infers the likely wait](evidence-format.md#interpreting-an-ipc-timeout) for instrumented delays. Go race tests in both configurations, embedded vet, the web build, model tests and portable lease test passed. Interactive desktop rendering and native execution remain unverified. The video predates the new lab and diagnosis.

## December 15, 2026 · Linux demo exported

The [Linux terminal demo](demo-capture.md) uses the new `faultline replay` command with synthetic reports. The command validates events in capture order, recomputes evidence, and shows the last actuator sample at each point on the monotonic timeline. Both Go race test configurations, Go vet with embedded assets, the production workbench build, browser model tests and portable lease test passed. GStreamer decoded all 3,840 frames of the 160-second export. Checks covered the 32 burned-in English cues, 1920×1080 resolution and absence of audio.

The current native attempt stopped before compilation at missing `qcc`. See the local transcript `build/qnx/acceptance-probe.RxO60P3A/probe/transcript.txt`. Native sample count remains zero. The next step is [SDK and guest setup](qnx-probe.md) on Mint, then the [native acceptance and recording procedure](demo-capture.md#prepare-the-evidence-on-mint). The live QNX demonstration remains incomplete.

## Phase E · Submission draft and recording plan

December 14, 2026. The [README](../README.md), [QNX source map](qnx-evidence.md), [Devpost text](DEVPOST.md), [rules checklist](submission.md), [IPC codelab](CODELAB.md) and [silent capture guide](demo-capture.md) are prepared. The Linux codelab was run with the 34-event synthetic delayed-reply trace and with a missing acknowledgment. Both reports were imported in a production-bundle DOM test. Event selection and per-run metrics were checked. The 23 subtitle cues end at 02:39, with at most two lines and 38 characters per line.

The native wrapper stopped at missing `qcc`. The guest, native measurements, actual screenshots and silent MP4 remain outstanding. Socket and desktop access were denied in the workspace. The next step on Mint is the [licensed setup](qnx-probe.md), then the standard acceptance suite with `-phase-b -repeat 5` and actual VM settings. Check the evidence before filming and revising outcome claims. Repository publication, YouTube upload and Devpost submission are owner actions.

## Phase D · Campaign runner and reports

On December 14, 2026, the local CLI validated the [17-run experiment](../scenarios/delayed-reply.json). The recording library now offers campaign HTML downloads. The summary includes all complete measurements alongside the existing passing-only statistics. The browser fixture was regenerated through the Go analyzer and its raw events are checked for reproducible offline results. [Campaign commands](campaigns.md) · [Instrumentation example](instrumentation.md)

Host checks passed for Go race tests with and without embedded UI assets, Go vet with embedded assets, five browser model tests, the production build, and portable lease tests. A DOM smoke test with simulated API responses checked the campaign link, fixture, disconnected state, empty native comparison, and request inspection. The documented C sample mapping was exercised with the Linux compiler.

Native verification remains blocked. The system has 72 GiB free. The SDK compiler and QEMU executable were unavailable. The probe stopped at the compiler check and wrote `build/qnx/acceptance-probe.gLvrlkIn/probe/transcript.txt`. The workspace denied loopback SSH and HTTP socket creation. A host connectivity failure check wrote a report with one incomplete attempt, zero complete trials, and no native timings. This check lives under ignored `build/phase-d-offline/`. The next native step is to complete the setup below, run the core and Phase B suite, and execute the campaign with actual VM settings. Interactive browser verification, QNX captures and the demonstration video remain pending.

## Phase C · Local browser workbench

The React workbench is served from the Go binary built by `make workbench`. It includes target status, actuator-driven conveyor and process state, operator controls, a monotonic IPC timeline, request inspection, recorded playback, report export, and comparison of matched QNX captures. Native and synthetic records have separate labels. See the [workbench guide](workbench.md).

Bring up the licensed QNX setup below to verify the IPC probe and collect the first native runs. The workbench can replay its labeled fixture while native setup is pending.

On December 11, 2026, the production build, browser model tests, Go race tests (with and without embedded assets), and portable lease tests passed. A production-bundle DOM smoke test used the fixture and simulated API responses. It exercised connection status, command acknowledgments, stale telemetry, an observed motion stop, and an incomplete report. The workspace blocked loopback socket creation and headless Firefox exited at launch. Interactive browser and live QNX verification remain pending.

## Phase B · Implemented in source, native verification pending

The Watchdog profile adds independent actuator expiry, a latch with fresh-data and explicit-rearm requirements, and separate transition, acknowledgment, and motion-sample events. The supervisor can inject delayed receive, retire and restart the sensor, replay a saved old-generation reading, and terminate the run-owned controller while preserving the actuator. Existing Baseline and Protected scenarios remain the core suite.

On December 10, 2026, `make test-lease`, `go test -race -count=1 ./...`, `go vet ./...`, and the Go CLI build passed. The native `-phase-b` wrapper stopped at `qcc` and saved `build/qnx/acceptance-probe.AELEtVhj/probe/transcript.txt`. After setting up QNX, run `bash scripts/accept-qnx.sh qnxuser@GUEST_IP -phase-b -repeat 5`. Phase B runs follow a passing native probe and core suite. Native builds and measurements remain blocked by the Phase A setup conditions below. [Phase B scenario details](conveyor.md#phase-b--independent-actuator-watchdog)

## Phase A · Blocked on native setup

Checked on December 10, 2026 IST. The workspace runs Linux Mint 22.3 on x86-64. The repository, `/home/rev`, and `/tmp` share a 98 GiB filesystem with **74 GiB available**. The host has 15 GiB RAM, 9.9 GiB available at inspection, 16 logical CPUs, Go 1.27.4, and OpenSSH. Use QNX Software Center's displayed install requirement and allow room for the unpacked guest image on the chosen volume. [QNX Software Center guide](https://www.qnx.com/download/download/77229/QNX_Software_Center_2.0_License_Manager_and_Users_Guide_20240911.pdf#page=38)

| Check | Outcome |
| --- | --- |
| SDP 8.0 and SDK headers | No environment script, SDK compiler (`qcc`), or `mkqnximage` found in the checked paths. The installed headers and toolchain version remain unverified. |
| QEMU and target image | No QEMU executable, running QNX guest, `/dev/kvm`, or QEMU Quick Start target package was visible in the workspace. The guest release, architecture, and VM settings remain unverified. |
| Native acceptance entry point | `FAULTLINE_SSH_PORT=2222 bash scripts/accept-qnx.sh qnxuser@127.0.0.1` returned status 2 at the probe compiler check. It saved `build/qnx/acceptance-probe.at4yrIrz/probe/transcript.txt` locally. |
| Guest SSH | `ssh -o BatchMode=yes -o ConnectTimeout=3 -p 2222 qnxuser@127.0.0.1 'uname -a'` returned status 255 at socket creation with `Operation not permitted` inside the workspace sandbox. |
| Host verification | `go test -race -count=1 ./...` and `go vet ./...` passed in `host/`. The acceptance, SSH probe, deployment, and target shell scripts passed syntax checks. |
| Native assertions and samples | Healthy, SEND timeout, REPLY timeout, and the conveyor scenarios are unverified. There are zero native captures or timing samples. |

## Phase A source audit

This audit used the published QNX SDP 8.0 C Library Reference and repository source. Recheck the declarations against the installed SDK and validate behavior on the guest during native acceptance.

| Area | Source findings |
| --- | --- |
| Timeout ordering | The probe client and Protected conveyor calls arm `TimerTimeout(CLOCK_MONOTONIC, _NTO_TIMEOUT_SEND \| _NTO_TIMEOUT_REPLY, …)` directly before `MsgSend()`. The receive loops arm their monotonic absolute deadline directly before `MsgReceive()`. Trace writes, clock reads, and connection operations sit outside those pairs. [TimerTimeout](https://www.qnx.com/developers/docs/8.0/com.qnx.doc.neutrino.lib_ref/topic/t/timertimeout.html) |
| Channel flags and pulses | The probe and conveyor channels set `_NTO_CHF_DISCONNECT` and leave `_NTO_CHF_UNBLOCK` clear. Receive buffers include `struct _pulse`. `rcvid == 0` selects the pulse path, which detaches the server-side `scoid` on disconnect. Test the unblocked client and expected late `MsgReply()` failure on QNX. [ChannelCreate](https://www.qnx.com/developers/docs/8.0/com.qnx.doc.neutrino.lib_ref/topic/c/channelcreate.html), [MsgReceive](https://www.qnx.com/developers/docs/8.0/com.qnx.doc.neutrino.lib_ref/topic/m/msgreceive.html) |
| Native message sizes | The probe checks the source length and reply capacity. The conveyor checks received and source lengths, the reserved field, and the request ID. Phase B added `dstmsglen` validation after this review because QNX can truncate a reply to the supplied capacity. Confirm the fixed-size transfers on the guest. [Message metadata](https://www.qnx.com/developers/docs/8.0/com.qnx.doc.neutrino.lib_ref/topic/m/_msg_info.html), [MsgReply](https://www.qnx.com/developers/docs/8.0/com.qnx.doc.neutrino.lib_ref/topic/m/msgreply.html) |
| Process cleanup | The agent tracks its child PIDs, marks cleanup, sends `SIGTERM` and then bounded `SIGKILL` if needed, and reaps with `waitpid(..., WNOHANG)`. The report requires matching launch and exit evidence. Check this on the guest with a blocked Baseline controller and again in the subsequent run. [waitpid](https://www.qnx.com/developers/docs/8.0/com.qnx.doc.neutrino.lib_ref/topic/w/waitpid.html) |
| Errors and stop evidence | The native loops distinguish interrupt, timeout, and late reply paths. Phase B changed sensor and controller sleep failures to propagate non-`EINTR` errors. The actuator changes `moving` before replying and emits `actuator_stop_ack` after `MsgReply()` succeeds. Phase B adds a separate transition record. Subsequent actuator samples carry motion state. [MsgReply](https://www.qnx.com/developers/docs/8.0/com.qnx.doc.neutrino.lib_ref/topic/m/msgreply.html) |

## Resume Phase A

1. In myQNX, request, accept, and deploy the free QNX SDP 8.0 non-commercial license. In QNX Software Center, install `com.qnx.qnx800` and `com.qnx.qnx800.quickstart.qemu` outside the repository. [QNX Everywhere](https://www.qnx.com/getqnx), [Software Center](https://www.qnx.com/download/group.html?programid=29178)
2. In your regular Mint terminal, install the QEMU dependencies if needed, unpack the target image, and boot it with `mkqnximage --run`. Use the guest IP or a loopback SSH forward. Set up guest SSH key access. [Exact commands](qnx-probe.md)
3. In a regular terminal at the repository root, source `~/qnx800/qnxsdp-env.sh`. Record `qcc -V`, QEMU version, accelerator, vCPU count, RAM, and image build. Run `bash scripts/accept-qnx.sh qnxuser@GUEST_IP -repeat 5`. When using a forward on port 2222, set `FAULTLINE_SSH_PORT=2222` and use `qnxuser@127.0.0.1`. Keep the printed acceptance directory in `runs/` for evidence review. [Acceptance guide](conveyor.md)

Phase A closes when the probe and conveyor assertions have been reviewed against native output, with the actual toolchain and guest configuration documented.
