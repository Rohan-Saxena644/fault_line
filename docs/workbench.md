# Local workbench

Build the React and TypeScript application into the Go executable.

```sh
npm --prefix web ci
make workbench
./build/faultline-workbench serve
```

Open **http://127.0.0.1:4310**. The default library looks under `runs/` and includes individual captures and captures inside acceptance directories. Use `serve -out DIRECTORY` for another output directory, or use **Import report** to view an exported JSON report during the current browser session.

Use `npm --prefix web test` for the browser-side model tests. Use `cd host && go test -race -tags workbench_ui ./...` after building the assets to verify the embedded page and API. For UI development, `npm --prefix web run dev` starts Vite at `http://127.0.0.1:5173` and forwards API requests to the Go server on port 4310. The Go server enforces loopback and same-origin requests.

## Connect QNX and run an experiment

Complete [the native setup and acceptance run](qnx-probe.md). The acceptance command deploys the agent. Start the workbench with the same SSH destination, plus the appropriate port if using a forward.

```sh
./build/faultline-workbench serve -ssh qnxuser@GUEST_IP
```

The target badge shows the OS release and architecture returned by the agent. Use the refresh button to verify the connection again. Select **Delayed sensor reply**, choose a **Baseline** or **Protected** profile, then enable **Trigger delay manually** for a 30-second run window. **Inject delay** queues the fault on the supervisor control path. The timeline shows when FaultLine observes it. **Stop run** requests harness cleanup. **Rearm** becomes available when the controller reports recovery readiness and the telemetry is current. Watch the actuator sample for motion after a rearm.

## Read the evidence

- The conveyor position and motion come from actuator state events. Stale telemetry indicates the most recent position observation has aged out or telemetry retrieval has failed.
- The timeline uses the target monotonic clock and preserves nanosecond timestamps in the event inspector. The request ID groups events across lanes. The evidence panel shows the finalized assertions and sequence/drop counts when the report arrives.
- **Recordings** includes a synthetic fixture for exploring the interface without a guest. **Recorded QNX** identifies local QNX captures and **Imported QNX report** identifies a file supplied through the browser. Use **Export report** to download the run manifest, events, metrics, and assertions.
- **Compare** uses passing QNX reports with matching scenario, deadline, delay, run limit, trigger mode, rearm-check mode, source revision, and VM identity. Protected and Watchdog must use the same IPC timeout. Baseline pairs with an IPC timeout equal to the application deadline. Older manifests lack the manual trigger flag and are treated as automatic. Record image build, QEMU version, accelerator, guest vCPU count, and guest RAM using the flags listed by `serve -h` or `accept -h`. Each column shows one recorded run.
- **Campaign reports** offers HTML downloads in Recordings and Compare. Use the [campaign guide](campaigns.md) for repeated-run variation and [metric definitions](evidence-format.md) for interpretation.
