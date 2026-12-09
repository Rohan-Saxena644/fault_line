# Silent demo capture plan

**Video incomplete.** The current workspace has no QNX guest, live conveyor, OBS, or FFmpeg, and the X display check failed. This plan and [draft subtitles](demo.srt) are for capturing the functioning delayed-reply path once it has passed QNX acceptance. Expected runtime is 2 minutes 40 seconds.

| Time | Capture |
| --- | --- |
| 0:00–0:20 | Start on the workbench. Show the connected QNX release and x86-64 target. Introduce the simulated conveyor and the delayed sensor reply. |
| 0:20–0:55 | Run Healthy, then switch to Baseline and trigger Delayed Reply. Freeze on the in-flight sensor request and the supervisor cleanup marker long enough to read both. |
| 0:55–1:40 | Repeat the same scenario in Protected. Show the sensor receive and injection, controller timeout, stop request, and actuator acknowledgment in order on the timeline. |
| 1:40–2:10 | Show the stopped state and current-reading readiness, then record manual rearm. Include crash and obsolete-reading coverage only if the captured QNX run verifies it. |
| 2:10–2:40 | Show the measured comparison and open the exported manifest and raw trace for the protected run. Finish on the three QNX processes and Go host in the architecture diagram. |

Record at 1920×1080 with desktop audio and microphone disabled. Capture each row as a short clip and trim transitions. Scrub the comparison and export against the stored runs. Confirm the on-screen deadline and observed latency are labeled separately. Hold each subtitle over the relevant view and adjust its timestamps to the final edit. Export an assembled silent `capture.mp4`, then burn in the checked subtitles with FFmpeg and inspect the result.

```sh
ffmpeg -i capture.mp4 -vf 'subtitles=docs/demo.srt' -c:v libx264 -crf 18 -pix_fmt yuv420p -an -movflags +faststart faultline-demo.mp4
ffprobe -v error -show_entries format=duration:stream=codec_type,width,height faultline-demo.mp4
```

Check that the duration is below 180 seconds, the stream list contains only video, and the subtitles are legible at 720p. Devpost asks for a publicly visible YouTube video showing the project functioning and a public repository with the code, license, and setup instructions. Confirm the deadline of December 16, 2026 at 00:30 IST in the submission plan. Publication and submission are manual. [Official QNX Global Hackathon rules](https://qnx.devpost.com/rules)
