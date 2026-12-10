# FaultLine submission checklist

Category is **Developer Tooling & Host Tools**. Target submission day is **December 15, 2026 IST**. Entries close **December 16, 2026 at 00:30 IST**, which is December 15 at 2:00 p.m. EST. [Official QNX Global Hackathon rules](https://qnx.devpost.com/rules)

| Item | Current status |
| --- | --- |
| Genuine QNX 8.0 evidence | Pending licensed SDP and booted x86-64 QEMU guest. Run the [probe](qnx-probe.md) and [acceptance suite](conveyor.md) to capture the native transcript and raw events. |
| Reproducible build and run instructions | Cross-compile, deployment, guest setup, and host build commands are documented. Confirm them against the first clean native run and record the actual SDK, guest release, and VM settings. |
| Public open-source repository | Original code has an [MIT license](../LICENSE). Before publication, check that the hosting site detects the license and the repository contains the source, evidence, and instructions needed by reviewers. Obtain the licensed QNX SDK and image from QNX. |
| English description | Draft after verification. Cover the delayed reply, what crosses native QNX channels, the recovery decision, the measured result, and known limits. Point reviewers to `target/probe/`, `target/conveyor/`, and the captured evidence. |
| Demonstration | Pending. Record the functioning project and verify that the silent export is under three minutes. [Capture plan and subtitles](demo-capture.md) |
| Codelab bonus | Use the [IPC probe tutorial](qnx-probe.md) after a successful native run verifies its steps. Supply its public URL in the tutorial field if entering the bonus. |

## Evidence to retain from the first native session

- Keep the directory printed by `scripts/accept-qnx.sh`. It contains the IPC probe transcript, the aggregate counts and assertions, and the per-run manifest, raw events, receipt times, and report.
- Check that the probe includes passing Healthy, SEND timeout, and REPLY timeout cases. Then review the Baseline cleanup, the matching Protected actuator stop acknowledgment, and the protected rearm result. Investigate a failed assertion before using its run in the demo.
- Record the QEMU version, accelerator, CPU count, guest RAM, image build, and sample count. Describe timings as observations from that VM. Review exported logs before placing them in the public repository.

Repository publication, public YouTube upload, and Devpost submission are owner steps. [Official submission requirements](https://qnx.devpost.com/rules)
