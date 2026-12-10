# QNX verification record

## 2026-12-08 host inspection

| Check | Observed |
| --- | --- |
| Host | Linux Mint 22.3 (Zena), Ubuntu 24.04 base, x86-64 |
| Resources | 16 logical CPUs, 15 GiB memory with 9.4 GiB available, 73 GiB free disk |
| Toolchain | Go 1.27.4, Node 26.13.1, npm 11.20.0, Linux GCC 13.3.0 |
| QNX environment | No QNX environment variables, `qcc`, Software Center command, SDK, or guest image found in the checked paths |
| Virtualization | No QEMU executable or `/dev/kvm` visible in this environment. APT lists QEMU 8.2. The sandbox disallows privileged commands, and an unprivileged APT download failed because it could not resolve `archive.ubuntu.com`. |

Both shell scripts passed syntax checks. The probe assertion script accepted synthetic logs for each case and rejected logs with missing or misordered evidence. A Linux run of `bash scripts/probe-qnx.sh localhost` stopped at the missing-`qcc` check and returned status 2. `sh scripts/probe-target.sh` rejected the Linux host as expected.

## Native execution

**Pending.** The native source and assertions are in `target/probe/` and `scripts/`. The QNX compiler, guest OS release, target architecture, QEMU runtime settings, and IPC output have yet to be observed. No capture or VM timing is claimed here.

When the licensed SDK and guest are available, use [the probe command](qnx-probe.md) and attach the resulting transcript after checking the captured environment and per-case assertions. Record QEMU acceleration, vCPU count, guest RAM, and image package build with the result.

## 2026-12-09 conveyor integration

The SDK and QEMU were still absent. `make conveyor` stopped at the `qcc` check. The QNX-specific conveyor implementation is in `target/conveyor/services.c`. The probe and service C sources passed Linux syntax checks using temporary declarations from the QNX C Library Reference. This checks C syntax and declared call types. The QNX headers, linker, and kernel behavior still need to be verified using the SDK and guest.

On Linux, the supervisor was exercised with temporary test workers. Normal completion, a blocked worker past the harness cutoff, duplicate delay commands, and operator stop each resulted in reaping all three run-owned child processes. The Go race-enabled tests used a fake SSH process and in-memory HTTP requests to exercise capture, partial traces, receipt clocks, controls, and playback. The workspace sandbox denied a loopback socket bind, so the HTTP listener itself could not be exercised here. Genuine QNX timings remain pending.

The `scripts/accept-qnx.sh` entry point was invoked and stopped at the first probe compiler check. With Linux test workers, the supervisor rejected an early rearm, accepted a ready rearm, and reaped its children. The protected rearm assertions and repeat summary were exercised with host fixtures. This verification record contains zero native timing samples.

## 2026-12-10 evidence handoff

The acceptance wrapper again stopped at the missing `qcc` check. The updated wrapper preserved that preflight transcript under `build/qnx/`. A direct SSH check against the expected loopback forward was denied at socket creation by the sandbox. Run the native acceptance command from the physical Linux terminal when the SDK and guest are ready. Host tests verified that acceptance preserves a supplied synthetic IPC transcript beside its report, including when the target check fails. Native execution remains pending.
