# FaultLine

FaultLine is a QNX 8.0 fault-injection workbench in development for the QNX Global Hackathon’s Developer Tooling & Host Tools category. Its first experiment measures how a native QNX client responds when a server delays receiving a request or delays replying to one it already received.

The repository includes the QNX probe, conveyor source, Go runner, and browser workbench. **Native verification is pending a licensed QNX SDP 8.0 installation and a booted x86-64 guest.** See the [QNX setup and probe](docs/qnx-probe.md) and [project status](docs/PROJECT_STATUS.md).

## Open the local workbench

Use Node.js 22.18 or later, npm, and Go. From the repository root, run:

```sh
npm --prefix web ci
make workbench
./build/faultline-workbench serve
```

Open **http://127.0.0.1:4310**. The initial playback is a labeled synthetic trace. To view captures, open **Recordings**. The default output directory is `runs/`. To start native experiments once the target agent is deployed, pass `-ssh qnxuser@GUEST_IP` or `-ssh qnxuser@127.0.0.1 -port 2222` to `serve`. See the [workbench guide](docs/workbench.md) for setup, provenance labels, and comparison requirements.

## Repeat an experiment

Check the [17-run delayed-reply campaign](scenarios/delayed-reply.json) locally after building the workbench.

```sh
./build/faultline-workbench accept -campaign scenarios/delayed-reply.json -plan
```

For native execution, use the [campaign guide](docs/campaigns.md). It covers VM metadata, timing assertions, incomplete attempts, and the downloadable HTML report. To adapt the sensor, see the [instrumentation example](docs/instrumentation.md).

## Run native acceptance

With the QNX SDK environment loaded and an SSH connection to the QNX guest, run:

```sh
bash scripts/probe-qnx.sh qnxuser@GUEST_IP
```

The command builds two x86-64 programs, copies them to the target, runs three IPC checks, and captures the transcript under `build/qnx/`. Use `FAULTLINE_SSH_PORT=2222` if the guest’s SSH port is forwarded to host port 2222.

The full acceptance command runs the IPC probe first, then builds and deploys the conveyor and collects Healthy, Baseline, Protected, and rearm evidence. The example uses SSH forwarded to the host loopback interface and assumes key-based SSH access or an authenticated SSH agent.

```sh
source "$HOME/qnx800/qnxsdp-env.sh"
FAULTLINE_SSH_PORT=2222 bash scripts/accept-qnx.sh qnxuser@127.0.0.1 -repeat 5
```

The acceptance command prints the aggregate report path. Its directory contains the native IPC transcript, the report, and each run’s raw events. `-repeat 5` requests five matched Baseline and Protected pairs. Omit it for one pair. See the [conveyor and runner guide](docs/conveyor.md) for manual controls and the HTTP service, the [evidence format](docs/evidence-format.md) for metrics, and the [submission checklist](docs/submission.md) for the remaining release work. Host tests use fixtures. Run them from `host/` with `go test -race ./...`.

Add `-phase-b` to the acceptance command to run the watchdog cases and additional faults after the core suite passes. `make test-lease` runs the portable motion-lease policy tests on the host. The native experiment results belong in the acceptance directory generated on the licensed QNX setup.

The original code is available under the [MIT License](LICENSE). Obtain QNX SDP and target images from QNX.
