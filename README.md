# FaultLine

**When a QNX service accepts a request and then goes silent, how do you prove the application recovered?**

FaultLine is a Linux developer tool for testing QNX 8.0 software. Its example is a simulated warehouse conveyor. The controller reads a sensor and commands a separate actuator. A delayed reading can leave the controller waiting while the belt continues to move. FaultLine follows one request across processes so you can distinguish failure detection, a stop reply, observed motion and eventual rearm.

**[Download the interactive trace lab](https://github.com/Rohan-Saxena644/fault_line/raw/refs/heads/main/docs/FaultLine.html)** · [Codelab](docs/CODELAB.md) · [QNX source map](docs/qnx-evidence.md)

Open the downloaded HTML in a modern browser, or double-click `docs/FaultLine.html` in a checkout. No installation, network or guest is needed. Follow **Next step** from the delayed sensor reply to a stationary sample. Switch to **Missing reply** to see the verdict change when an acknowledgment disappears. **Controller loss** shows the independent motion lease. All three lessons use synthetic events.

![Linux terminal demo with synthetic request 2 highlighted at the timeout](docs/host-replay.png)

**Current evidence.** The Linux build, offline analyzer, campaign planner and synthetic playback have been exercised. The QNX C implementation awaits compilation and execution on a licensed SDP 8.0 installation and an x86-64 QEMU guest. Native sample count is zero. [Verification record](docs/qnx-evidence.md) · [Project status](docs/PROJECT_STATUS.md)

## Try the analyzer in under a minute

From the repository root on Linux with Go 1.22 or later, run the included synthetic delayed-reply exercise.

```sh
mkdir -p build
(cd host && go build -o ../build/faultline ./cmd/faultline)
./build/faultline report \
  -manifest examples/delayed-reply/manifest.json \
  -events examples/delayed-reply/events.ndjson > build/lab.json
./build/faultline replay build/lab.json
```

Type `11` and press Enter to jump to the fault. Press Enter to advance, or type `p` to step back, `s` for the summary and `q` to quit. Confirm each command with Enter. The clock starts at the earliest event. The motion label follows the latest actuator sample through the selected event. Redirect output to get a plain summary. Try `./build/faultline replay web/src/fixture.json` for the synthetic controller-loss case. [Linux demo and captions](docs/demo-capture.md)

Request 2 in this **fixture** times out 78 ms after injection. Its stop reply follows 2 ms later. The trace contains a stationary sample but lacks the exact transition event, so the motion-stop duration is unavailable. These numbers demonstrate the analyzer's arithmetic on test inputs. [Raw test events](examples/delayed-reply/events.ndjson) · [Hands-on IPC codelab](docs/CODELAB.md)

In the summary, look for **Inferred REPLY wait**. The event IDs link the request, server receipt, delay and timeout. The offline lab displays the same diagnosis under Evidence. This is an application-level inference. It does not sample kernel thread state. [How the inference works](docs/evidence-format.md#interpreting-an-ipc-timeout)

## Open the workbench

Use Node.js 22.18 or later, npm, Make and Go. The build embeds React, TypeScript and Tailwind assets in a single Go executable.

```sh
npm --prefix web ci
make workbench
./build/faultline-workbench serve
```

To rebuild the standalone HTML from these same views and the Go analyzer, run `make lab` after installing the web dependencies.

Open **http://127.0.0.1:4310**. The initial synthetic fixture illustrates controller termination. To inspect the delayed-reply exercise, choose **Recordings → Import report** and select `build/lab.json`. Choose **Jump to event → Fault applied**. Follow request 2 in the inspector and scrub the timeline to see the actuator sample change. Export the report to keep the original events.

The target badge tracks connectivity independently of the last actuator observation. Missing evidence appears as unavailable. **Compare** matches passing native runs with equivalent timing and environment settings. **Campaign reports** includes downloadable HTML summaries of all complete traces, including failures. [Workbench guide](docs/workbench.md)

## Architecture

```mermaid
flowchart LR
    subgraph host[Linux host]
        UI[React workbench] <--> |Loopback HTTP| Go[Go runner and analyzer]
        Go --> Files[Manifests, events, JSON and HTML]
    end
    subgraph target[QNX 8.0 · x86-64 QEMU]
        Agent[C supervisor]
        Agent --> |Launch and control| Sensor
        Agent --> |Launch| Controller
        Agent --> |Launch| Actuator
        Controller <-->|Sensor IPC| Sensor
        Controller <-->|Independent actuator IPC| Actuator
        Sensor & Controller & Actuator --> |Event pipe| Agent
    end
    Go --> |SSH commands| Agent
    Agent --> |NDJSON| Go
```

The supervisor controls only its own experiment processes. The actuator owns position and motion. The controller uses a separate connection for stopping, then waits for fresh data and explicit rearm. The Watchdog profile adds an actuator-owned motion lease. See the [native scenario matrix](docs/conveyor.md), [evidence definitions](docs/evidence-format.md), and [service adapter](docs/instrumentation.md).

## Run on QNX 8.0

Obtain the QNX SDP 8.0 non-commercial license, Linux SDK and Quick Start Target Image for QEMU from QNX. Install them outside this checkout. Boot the guest and configure key-based SSH. The cross-compiler is `qcc -Vgcc_ntox86_64`. [QNX setup and the native probe](docs/qnx-probe.md) · [QNX Everywhere](https://www.qnx.com/getqnx)

The following example assumes host port 2222 forwards to guest SSH. For direct networking, replace the destination with the guest address and omit the port settings. Set the five VM variables from your actual image and QEMU launch as described in the [campaign guide](docs/campaigns.md).

```sh
source "$HOME/qnx800/qnxsdp-env.sh"
export FAULTLINE_SSH_PORT=2222
guest=qnxuser@127.0.0.1
ssh -o BatchMode=yes -p 2222 "$guest" 'uname -a'
vm=()
if [[ -n ${GUEST_CPUS:-} && -n ${GUEST_RAM_MIB:-} ]]; then
  vm=(-image "${IMAGE_BUILD:-}" -qemu "${QEMU_VERSION:-}" -accelerator "${ACCELERATOR:-}" -vcpus "$GUEST_CPUS" -memory-mib "$GUEST_RAM_MIB")
fi
bash scripts/accept-qnx.sh "$guest" -phase-b -repeat 5 "${vm[@]}"
```

The wrapper first builds and runs the Healthy, SEND and REPLY probes. Passing all three unlocks deployment of the conveyor. The standard suite compares Baseline and Protected over five pairs, checks rearm, then runs the extended cases if the core suite passes. Inspect the printed acceptance directory for `ipc-probe.txt`, `acceptance.json`, `acceptance.html`, and each run's raw events and receipt times. A run with missing VM settings can still be inspected individually. The comparison view requires all five settings.

To launch the local UI against the deployed agent, use the same terminal and VM settings.

```sh
./build/faultline-workbench serve -ssh "$guest" -port 2222 "${vm[@]}"
```

For an interactive recovery run choose **Delayed sensor reply → Protected → Trigger delay manually**. Start the run, wait for moving samples, inject the delay, inspect the timeout and stopped motion, and rearm when ready. **Stop run** ends the experiment through the supervisor. [Silent demo capture guide](docs/demo-capture.md)

## Run a campaign

Validate the [17-attempt schedule](scenarios/delayed-reply.json) offline with the first command. The second command uses the guest settings above and runs the native probe before the schedule.

```sh
./build/faultline accept -campaign scenarios/delayed-reply.json -plan
bash scripts/accept-qnx.sh "$guest" -campaign scenarios/delayed-reply.json "${vm[@]}"
```

Observe timing on the documented VM. The project models software state on a simulated belt. Physical stopping distances, certification, and hardware timing guarantees are outside the experiment.

## Verify the host build

Run after building the workbench. A C11 compiler is needed for the portable lease tests and Go's race detector.

```sh
make test-lease
npm --prefix web test
(cd host && go test -race ./...)
(cd host && go test -race -tags workbench_ui ./...)
```

## License

FaultLine's original code is released under the [MIT License](LICENSE). See [third-party notices](THIRD_PARTY.md) for bundled UI dependencies. Obtain QNX software and licenses separately from QNX.
