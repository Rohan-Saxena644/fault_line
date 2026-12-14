# Run a FaultLine campaign

A campaign is a JSON schedule of bounded experiments. The runner starts one agent at a time and writes the outcome of every attempt to a new acceptance directory.

## Check the configuration on Linux

From the repository root, build the CLI and validate the included schedule. This prints the resolved cases locally. It requires Go and the source tree.

```sh
(cd host && go build -o ../build/faultline ./cmd/faultline)
./build/faultline accept -campaign scenarios/delayed-reply.json -plan
```

The [example campaign](../scenarios/delayed-reply.json) requests 17 runs. Round one runs Healthy, Baseline, Protected, Watchdog, and the Protected rearm check. The next four rounds repeat the three matched delay cases in file order. All three use an 80 ms application deadline, 2,000 ms sensor delay, and 1,500 ms supervisor cutoff. Baseline leaves the IPC timeout disabled. Protected and Watchdog use an 80 ms IPC timeout. Watchdog also enables a 350 ms actuator lease.

## Execute on QNX

Complete the [SDK and guest setup](qnx-probe.md). Run the default acceptance suite on a new target first. Substitute the guest address and the actual VM settings. The commands assume a guest reachable directly over SSH. With a loopback forward, use `FAULTLINE_SSH_PORT=2222` and `qnxuser@127.0.0.1`.

```sh
source "$HOME/qnx800/qnxsdp-env.sh"
bash scripts/accept-qnx.sh qnxuser@GUEST_IP -phase-b
bash scripts/accept-qnx.sh qnxuser@GUEST_IP -campaign scenarios/delayed-reply.json \
  -image "$IMAGE_BUILD" -qemu "$QEMU_VERSION" -accelerator "$ACCELERATOR" \
  -vcpus "$GUEST_CPUS" -memory-mib "$GUEST_RAM_MIB"
```

Use the package build from QNX Software Center, the version shown by `qemu-system-x86_64 --version`, and the accelerator, CPU count, and RAM used to launch QEMU. The host records the Git revision, adding `+dirty` for uncommitted changes. Use a committed checkout for reproducible captures. The wrapper runs Healthy, SEND and REPLY probes before deployment. An unsuccessful probe leaves its own transcript and blocks conveyor execution.

## Edit a case

Use schema 1. A file can contain 1–16 cases, up to 20 repetitions per case, 100 attempts in total, and 64 KiB of JSON. Case names must be unique, 1–48 characters long, start with a letter or digit, and use letters, digits, underscores or hyphens. Custom cases use round-robin order. The default suite uses a separate standard order with extended cases gated on a passing core suite. The `-phase-b` and `-repeat` options configure the default suite.

- Set `scenario`, `profile`, and `config` using the [scenario matrix](conveyor.md). Set `repetitions` on every case. Trigger and cleanup are fixed by the instrumented scenario. The delay trigger follows the third valid reading.
- Use integer milliseconds. Set a positive `deadline_ms`, a larger `run_limit_ms` up to 60,000, and a `sensor_timeout_ms` shorter than the run limit. Use zero for Baseline. Set `sensor_delay_ms` above the deadline for delayed receive or reply, up to 60,000. Use zero for other scenarios.
- Watchdog requires `lease_ms` from 200 through 5,000 and shorter than the cutoff. For the protected rearm test, set `rearm_check` and allow at least the sensor delay plus 1,400 ms. The supervisor rejects an early rearm and the host waits for fresh data plus a stopped hold before trying again.
- Optional `config.assertions` add upper bounds to the scenario checks. Use `max_deadline_misses` from 0 through 10,000, `max_fault_to_motion_stop_ms` or `max_recovery_ms` from 1 through 60,000. A missing measurement produces an unknown assertion and prevents a pass. The example's 150 ms stop and 3,000 ms recovery thresholds are test inputs. Native observations are pending.

## Read the report

The CLI prints the path to `acceptance.json`. The sibling `acceptance.html` is a self-contained report. With the [Go workbench](workbench.md) pointed at the same output root, use **Recordings → Campaign reports → Download HTML**.

Each attempt has one outcome. Complete runs pass when all required assertions pass. Other complete runs count as failed. Capture failures and unfinished attempts count as incomplete. The runner writes an incomplete entry before contacting the target and replaces it after collection. A launch error or target identity change stops further scheduling. A failed assertion stays visible and allows later custom cases to run. Each recorded run ID links the attempt to its directory containing the manifest, events, receipt times, and detailed report.

The HTML uses all available measurements from complete traces, including failed checks. JSON stores that distribution under each summary's `all_complete` field. The existing timing fields on the summary retain their passing-only definition. Each distribution includes its own sample count, nearest-rank median and p95, minimum, and maximum in target nanoseconds. The HTML converts durations to milliseconds. Missing observations remain unavailable. See [evidence definitions](evidence-format.md) and [the instrumentation example](instrumentation.md).
