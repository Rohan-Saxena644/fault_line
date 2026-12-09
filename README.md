# FaultLine

FaultLine is a QNX 8.0 fault-injection workbench in development for the QNX Global Hackathon’s Developer Tooling & Host Tools category. Its first experiment measures how a native QNX client responds when a server delays receiving a request or delays replying to one it already received.

The QNX probe, conveyor source, Go runner, and local HTTP API are in the repository. **Native verification is pending a licensed QNX SDP 8.0 installation and a booted x86-64 guest.** See the [QNX setup and probe](docs/qnx-probe.md) and the [verification record](docs/qnx-evidence.md).

With the QNX SDK environment loaded and an SSH connection to the QNX guest, run:

```sh
bash scripts/probe-qnx.sh qnxuser@GUEST_IP
```

The command builds two x86-64 programs, copies them to the target, runs three IPC checks, and captures the transcript under `build/qnx/`. Use `FAULTLINE_SSH_PORT=2222` if the guest’s SSH port is forwarded to host port 2222.

After the probe passes on QNX, build and deploy the conveyor, then run all three initial acceptance cases. The example uses an SSH port forwarded to the host loopback interface. The runner uses key-based SSH access or an authenticated SSH agent.

```sh
FAULTLINE_SSH_PORT=2222 bash scripts/deploy-qnx.sh qnxuser@127.0.0.1
(cd host && go build -o ../build/faultline ./cmd/faultline)
build/faultline check -ssh qnxuser@127.0.0.1 -port 2222
build/faultline accept -ssh qnxuser@127.0.0.1 -port 2222
```

The acceptance command prints the report path. See the [conveyor and runner guide](docs/conveyor.md) for manual controls and the HTTP service, and the [evidence format](docs/evidence-format.md) for the recording format and metrics. Host tests use fixtures. Run them from `host/` with `go test -race ./...`.

The original code is available under the [MIT License](LICENSE). Obtain QNX SDP and target images from QNX.
