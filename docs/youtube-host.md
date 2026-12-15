# FaultLine | When a Sensor Goes Silent — QNX 8.0 Host Tool Demo

What can a trace tell us about a conveyor after a sensor misses its deadline?

Follow one request through FaultLine's Linux analyzer. See how a stop acknowledgment differs from a stationary belt sample, why an early rearm fails, and what happens when a key event goes missing.

This silent walkthrough uses two labeled synthetic traces. It shows the working Go CLI and the QNX C probe source. Native QNX execution and timing verification are pending.

Source and instructions — https://github.com/Rohan-Saxena644/fault_line
Interactive trace lab — https://github.com/Rohan-Saxena644/fault_line/raw/refs/heads/main/docs/FaultLine.html
Codelab — https://github.com/Rohan-Saxena644/fault_line/blob/main/docs/CODELAB.md

00:00 When a sensor goes silent

00:19 Follow a healthy request

00:30 Find the delayed reply

00:41 Inspect the QNX timeout code

00:53 Trace detection and stop

01:14 Check recovery and rearm

01:38 Read the timing evidence

01:56 Explore controller loss and lease expiry

02:15 Remove the stop acknowledgment

02:27 Validate a campaign plan

Follow along with the first two exercises in docs/CODELAB.md in the FaultLine repository.
