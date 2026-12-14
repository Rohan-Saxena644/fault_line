# Silent demo capture guide

## Linux host demo

The local export `build/FaultLine-Linux-Host-Demo.mp4` runs 2 minutes 40 seconds. It contains a single 1920×1080 VP9 stream at 24 fps, burned-in [English captions](host-demo.srt) and no audio. The [YouTube title and description](youtube-host.md) refer to this cut only. The MP4 and its first-frame thumbnail are local build artifacts.

The edit uses terminal output captured from the Linux CLI, with pauses and cuts for reading. The time column always shows offsets from the first trace event. Both traces are synthetic. Reproduce the delayed reply and missing acknowledgment with the [first two exercises](CODELAB.md). Inspect the watchdog fixture with `./build/faultline replay web/src/fixture.json` starting at sequence 16. The final command, `./build/faultline accept -campaign scenarios/delayed-reply.json -plan`, validates a plan offline. No campaign trials ran in the video.

## Native QNX video remains incomplete

The workspace lacks the licensed SDK and QEMU guest, blocks loopback sockets, and cannot open the desktop display. Firefox exited with status 139 in a headless launch. Playwright, OBS, FFmpeg and FFprobe were unavailable. No native footage or screenshots have been captured. The separate [native caption draft](demo.srt) covers a planned 160-second edit. Use the following steps only for that edit.

## Prepare the evidence on Mint

1. Complete the [guest setup](qnx-probe.md). Use the [README commands](../README.md) to build the embedded workbench, record the real VM settings, and run the default suite with `-phase-b -repeat 5`. Keep the complete acceptance directory and transcript. Check for all three probe passes and review every attempted case. Resolve failed assertions before recording those behaviors.
2. Run the [17-attempt campaign](campaigns.md) with the same VM settings. Retain the campaign HTML and JSON. Use one output directory for the demo so the comparison and run library cover the intended captures. Use the same `-out` directory with the runner and workbench.
3. Start the embedded server against the deployed agent. Open **http://127.0.0.1:4310**. The opening fixture is a rehearsal aid. Select a verified native run before filming. Use **Refresh** to renew target identification before a live run. Keep source badges, run IDs and telemetry warnings visible throughout. A recorded run should carry the **Recorded QNX** badge.
4. Record the application window at 1920×1080, 30 fps. Use OBS Window Capture with all audio sources disabled, or an equivalent screen recorder. Crop unrelated tabs, private paths and notifications. Keep the lower portion clear for captions. Collect separate clips. For stills, capture the actual native timeline and comparison in the browser at full resolution. Verify the run IDs against the reports before adding those screenshots to the README.

## Shot list

| Edit time | Action and required evidence |
| --- | --- |
| 00:00–00:15 | Start on a native delayed-reply recording. Select **Jump to event → Fault applied** and frame the request ID, process lanes and last motion sample. |
| 00:15–00:35 | Refresh the target. Show the reported QNX release and architecture. Run **Healthy operation / Protected**. Replay the short capture, select a sensor request and follow the reply in the inspector. |
| 00:35–00:55 | Choose **Delayed sensor reply / Baseline** with automatic injection. Record the run, then replay the fault, a subsequent moving sample and `cleanup_started` with reason `harness_timeout`. Hold on the absence of an application stop for that request. |
| 00:55–01:20 | Repeat with **Protected** and the same automatic delay. Show `request_received`, `fault_applied`, `request_timeout`, `stop_request`, the actuator transition and reply, then the first stationary sample. Use **Jump to event** for short intervals. Hold on the Evidence panel so the budget and observed duration can be read. |
| 01:20–01:50 | Only after a passing controller-termination assertion, run **Controller termination / Watchdog**. Inspect the final grant, controller termination and exit, matching `watchdog_expired`, a stationary sample and later cleanup. Check that no controller stop command explains the stop. If this case is unavailable, replace cues 13–16 and this segment with verified SEND and REPLY probe footage. |
| 01:50–02:10 | Use the accepted rearm trial for the recorded early `rearm_rejected` and fresh reading. Cut to a new, clearly labeled live **Protected** run with **Trigger delay manually** enabled. Wait for motion, click **Inject delay**, wait for readiness, click **Rearm**, and show a new moving actuator sample. Keep the separate run IDs visible across the cut. |
| 02:10–02:30 | Open **Compare → Load QNX reports**. Note the displayed run IDs. Show the matching VM and timing settings. Open **Download HTML** to show all complete campaign observations, counts, failures and missing data. Return to the chosen recorded run and click **Export report**. Show its manifest, assertions and events. |
| 02:30–02:40 | Show the architecture diagram and close on the workbench title. Keep the final caption legible until 02:39. |

Preserve original timing labels when freezing or scrubbing. Read back the trial IDs, profile, fault and request IDs, timeout configuration, observed measurements and denominators against the corresponding JSON. Use `null` as unavailable. Adjust the subtitle file after any change to the edit.

## Encode and check the silent file

Place the assembled 160-second 1080p screen capture in `build/capture.mp4`. From the repository root, use an FFmpeg build with libass and libx264. The command maps only the first video stream and burns the English captions into the picture.

```sh
ffmpeg -n -i build/capture.mp4 -map 0:v:0 -an -sn -dn -map_metadata -1 \
  -vf "subtitles=docs/demo.srt:force_style='FontName=DejaVu Sans,FontSize=19,Outline=2,MarginV=19'" \
  -c:v libx264 -crf 18 -pix_fmt yuv420p -movflags +faststart build/faultline-demo.mp4
ffprobe -v error -show_entries format=duration:stream=codec_type,width,height \
  -of json build/faultline-demo.mp4 > build/video-info.json
python3 - <<'PY'
import json
from pathlib import Path
info = json.loads(Path("build/video-info.json").read_text())
assert [s["codec_type"] for s in info["streams"]] == ["video"], info
assert 159 <= float(info["format"]["duration"]) < 180, info
print(info)
PY
```

Watch the entire export at 720p and check small labels, subtitle contrast, line wrapping, and unobscured evidence. Verify that the last caption ends before the video. Review rights for everything visible. The owner publishes the approved video publicly on YouTube and supplies its link on Devpost. [Official rules](https://qnx.devpost.com/rules)
