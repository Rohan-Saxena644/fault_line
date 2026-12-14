# QNX Global Hackathon submission checklist

Reviewed December 14, 2026 against sections 1, 3, 4 and 6 of the [official rules](https://qnx.devpost.com/rules). Aim to submit on **December 15 IST**. The closing time is **December 16, 2026 at 00:30 IST**, equivalent to December 15 at 2 p.m. EST. [Official schedule](https://qnx.devpost.com/details/dates)

## Entry review

| Requirement | Evidence and remaining work |
| --- | --- |
| Registration and eligibility | Owner confirms Devpost registration, eligibility, team details, rights and all required form fields. |
| Project period | Local history begins December 8, 2026, within the November 2–December 15 submission period. Confirm the project's origin. If based on earlier work, explain the substantial changes made during the period. |
| One category | Select **Developer Tooling & Host Tools**. The Linux analyzer and runner target QNX 8.0 software. |
| Working project and QNX connection | Reviewers can run the [Linux exercise](CODELAB.md) and inspect the [QNX source map](qnx-evidence.md). The rules allow host tools to show QNX-specific functionality and output. Native compilation and guest execution remain pending for the intended demonstration. |
| Reproduction | [README](../README.md) includes host tests, guest setup, QNX 8.0, QEMU x86-64 and the qcc variant. Record actual SDK build, guest release and VM settings with native outputs. Verify a clean checkout before publication. |
| Public repository | Owner publishes the source, assets, instructions and approved evidence on GitHub, GitLab or Bitbucket. Check detection of the [MIT license](../LICENSE) in About, [dependency notices](../THIRD_PARTY.md), and anonymous access. Keep it freely accessible through January 29, 2027 at 5 p.m. EST. Obtain licensed QNX components separately. |
| English text | [Devpost copy](DEVPOST.md) describes the tested host features and marks the native work pending. Check every claim against the final revision, run evidence and video before pasting it. |
| YouTube demonstration | The [Linux CLI cut](demo-capture.md) is 2:40 with burned-in captions and zero audio tracks. It uses synthetic traces. Native footage remains outstanding. Owner reviews the chosen cut, checks rights, adds the public repository URL to the description, publishes on YouTube and supplies the video URL on Devpost. [Host upload copy](youtube-host.md) · [Native caption draft](demo.srt) |
| Best Codelab/Tutorial | Provide the public URL of the [English codelab](CODELAB.md) in the designated tutorial field. Its Linux portion is reproducible. Validate the guest exercises on QNX. |
| Best Use of QNX-specific Technologies | Point judges to the native SEND and REPLY probe, independent actuator connection, monotonic timeout logic and motion lease. Include verified traces when available. |
| Final handoff | Owner checks all URLs while signed out, compares the exact public revision with the recorded version, and submits before the deadline. |

## Evidence checklist for this demo

1. Retain the acceptance folder, including the probe transcript and every attempted trial. Confirm Healthy, SEND and REPLY checks pass in the transcript.
2. For the matched delay pair, verify equivalent settings, request IDs within each run, baseline harness cleanup, timeout and stop acknowledgment, and the separate motion observation. Inspect the rearm case for rejection, fresh data, stopped hold, explicit command and motion.
3. Verify the controller exit, lease expiry and stationary sample before showing independent stopping. Review all failed and incomplete attempts. Keep counts and sample sizes visible with VM settings.
4. Review transcripts for private hostnames, paths and identifiers. Publish only owner-approved evidence. Keep credentials, guest images, SDK files and licenses outside the public tree.

The four equally weighted judging criteria cover technical implementation, design, impact, and innovation. The shortest review path is the request trace in the codelab, the workbench demonstration, and the campaign report. [Official judging criteria](https://qnx.devpost.com/rules)
