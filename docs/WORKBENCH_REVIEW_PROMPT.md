# FaultLine UI improvement prompt

Review the existing React workbench as an operator diagnosing a single delayed sensor reply on QNX. Preserve the Go API and use the original monotonic event timestamps. Start with the synthetic fixture and repeat the review with a native capture when available.

Make it possible to identify the target and evidence source, see the actuator’s latest observed motion, locate the fault and its request, inspect the correlated events, and export evidence in one pass. Keep target connectivity, process lifecycle, actuator motion, and replay position visible as separate concepts. Prefer legible typography, compact labels, accessible signals, and layouts that keep the request inspector usable on a narrow screen.

Exercise an unavailable target, a pending stop command, a stale trace, an incomplete report, and a missing timing measurement. A stopped indication requires an actuator event. A matched comparison requires QNX captures with equivalent experiment conditions and verified assertions. Keep fixture checks and QNX checks identifiable in the verification record.
