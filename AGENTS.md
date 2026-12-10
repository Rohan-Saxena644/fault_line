# FaultLine repository instructions

Read [Project status](docs/PROJECT_STATUS.md) and the user's current phase before modifying the project. Preserve the native IPC probes and conveyor, Go runner and HTTP API, acceptance scripts, existing changes, and the distinction between host fixtures and QNX captures.

- Phase A covers the SDK and target checks, native probe and conveyor runs, the source audit, and recorded evidence. Stop at native completion or the manual setup blocker. Require user authorization before starting the next phase.
- Use the official QNX SDP 8.0 references and installed SDK headers to check native API calls. The probe must pass Healthy, SEND timeout, and REPLY timeout on QNX before conveyor acceptance. Keep failing assertions and incomplete traces visible.
- Obtain user approval before installing licensed software, changing system permissions, or creating paid resources. Keep SDK packages, VM images, licenses, and credentials outside the repository.
- Run host tests with `cd host && go test -race ./...`. Report those independently from QNX compiler and guest outcomes. Use the captured QEMU settings when describing timings.
- Keep experiment controls scoped to the run's own processes on the authorized development target. Keep publishing and final submission with the user.
