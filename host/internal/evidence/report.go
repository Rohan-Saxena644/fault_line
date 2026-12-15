package evidence

import (
	"fmt"
	"sort"
)

const nsPerMS = 1000000

type Latency struct {
	Samples int    `json:"samples"`
	MinNS   uint64 `json:"min_ns"`
	P50NS   uint64 `json:"p50_ns"`
	P95NS   uint64 `json:"p95_ns"`
	MaxNS   uint64 `json:"max_ns"`
}

type Deadlines struct {
	Observed int `json:"observed"`
	Misses   int `json:"misses"`
	Unknown  int `json:"unknown"`
}

type Metrics struct {
	RequestLatency    *Latency   `json:"request_latency"`
	Deadlines         *Deadlines `json:"deadlines"`
	FaultToDetection  *uint64    `json:"fault_to_detection_ns"`
	DetectionToStop   *uint64    `json:"detection_to_stop_ns"`
	FaultToStop       *uint64    `json:"fault_to_stop_ns"`
	FaultToMotionStop *uint64    `json:"fault_to_motion_stop_ns"`
	WatchdogOverrun   *uint64    `json:"watchdog_overrun_ns"`
	Recovery          *uint64    `json:"recovery_ns"`
}

type Assertion struct {
	Name   string `json:"name"`
	Result string `json:"result"`
}

type Report struct {
	Manifest      Manifest    `json:"manifest"`
	Complete      bool        `json:"complete"`
	Wait          *IPCWait    `json:"inferred_ipc_wait,omitempty"`
	MissingEvents uint32      `json:"missing_events"`
	DroppedEvents *uint32     `json:"dropped_events"`
	Issues        []string    `json:"issues"`
	Assertions    []Assertion `json:"assertions"`
	Metrics       Metrics     `json:"metrics"`
	Events        []Event     `json:"events"`
}

type requestTrace struct {
	started    Event
	received   Event
	fault      Event
	result     Event
	stop       Event
	stopped    Event
	transition Event
	ready      Event
}

func (r *requestTrace) record(event Event) bool {
	var destination *Event
	switch event.Kind {
	case "sensor_request":
		destination = &r.started
	case "request_received":
		destination = &r.received
	case "fault_applied":
		destination = &r.fault
	case "sensor_reply", "request_timeout", "sensor_unavailable", "stale_rejected":
		destination = &r.result
	case "stop_request":
		destination = &r.stop
	case "actuator_stop_ack":
		destination = &r.stopped
	case "actuator_stopped":
		destination = &r.transition
	case "ready_to_rearm":
		destination = &r.ready
	default:
		return false
	}
	if destination.Sequence != 0 {
		return false
	}
	*destination = event
	return true
}

func sameProcess(a, b Event) bool {
	return a.Process == b.Process && a.PID == b.PID && a.Generation == b.Generation
}

func (r *requestTrace) valid() bool {
	if r.started.Sequence == 0 {
		return false
	}
	for _, event := range []Event{r.received, r.fault, r.result, r.stop, r.stopped, r.transition, r.ready} {
		if event.Sequence == 0 {
			continue
		}
		if event.MonotonicNS < r.started.MonotonicNS {
			return false
		}
		if event.Process == "controller" && !sameProcess(r.started, event) {
			return false
		}
	}
	return true
}

func Analyze(manifest Manifest, events []Event, captureIssues ...string) Report {
	report := Report{Manifest: manifest, Events: events}
	report.Issues = append(report.Issues, captureIssues...)
	var start, cleanup, end Event
	var sequence uint32
	requests := make(map[uint32]*requestTrace)
	requestOrder := make([]uint32, 0)
	for _, event := range events {
		report.MissingEvents += event.Sequence - sequence - 1
		sequence = event.Sequence
		switch event.Kind {
		case "run_started":
			if start.Sequence != 0 {
				report.Issues = append(report.Issues, "duplicate run start")
			}
			start = event
		case "cleanup_started":
			if cleanup.Sequence != 0 {
				report.Issues = append(report.Issues, "duplicate cleanup marker")
			}
			cleanup = event
		case "run_ended":
			if end.Sequence != 0 {
				report.Issues = append(report.Issues, "duplicate run end")
			}
			end = event
		case "process_started", "process_ready", "process_exited", "fault_armed", "late_reply", "controller_state", "actuator_state",
			"rearm_accepted", "rearm_rejected", "rearmed", "receive_paused", "receive_resumed", "sensor_terminated",
			"controller_terminated", "sensor_connected", "stale_sent", "lease_granted", "lease_rejected", "watchdog_expired":
		default:
			if requests[event.Request] == nil {
				requests[event.Request] = &requestTrace{}
				requestOrder = append(requestOrder, event.Request)
			}
			if !requests[event.Request].record(event) {
				report.Issues = append(report.Issues, fmt.Sprintf("duplicate %s phase for request %d", event.Kind, event.Request))
			}
		}
	}
	if start.Sequence != 1 || cleanup.Sequence <= start.Sequence ||
		end.Sequence != sequence || end.Sequence <= cleanup.Sequence ||
		start.MonotonicNS > cleanup.MonotonicNS || cleanup.MonotonicNS > end.MonotonicNS ||
		!sameProcess(start, cleanup) || !sameProcess(start, end) {
		report.Issues = append(report.Issues, "missing or inconsistent run lifecycle events")
	}
	if cleanup.Reason == "agent_error" {
		report.Issues = append(report.Issues, "target agent ended the run with an error")
	}
	if report.MissingEvents != 0 {
		report.Issues = append(report.Issues, "sequence gaps in the event stream")
	}
	report.DroppedEvents = end.DroppedEvents
	if report.DroppedEvents == nil || *report.DroppedEvents > 0 {
		report.Issues = append(report.Issues, "target reports dropped events or did not provide a drop count")
	}
	if manifest.Source == "qnx" && !observedCleanup(events) {
		report.Issues = append(report.Issues, "missing matching launch and exit evidence for conveyor processes")
	}
	for _, event := range events {
		if event.MonotonicNS < start.MonotonicNS || (end.Sequence != 0 && event.MonotonicNS > end.MonotonicNS) {
			report.Issues = append(report.Issues, "event timestamp outside the run interval")
			break
		}
	}
	for _, id := range requestOrder {
		if !requests[id].valid() {
			report.Issues = append(report.Issues, fmt.Sprintf("missing or inconsistent phases for request %d", id))
		}
	}
	report.Complete = len(report.Issues) == 0
	report.Assertions = []Assertion{{Name: manifest.Scenario, Result: "unknown"}}
	if manifest.Config.RearmCheck {
		report.Assertions = append(report.Assertions, Assertion{Name: "rearm after fresh data", Result: "unknown"})
	}
	if !report.Complete {
		report.checkLimits()
		return report
	}
	report.Metrics, report.Assertions[0].Result = measure(manifest, events, requests, cleanup)
	report.Wait = inferWait(manifest, events, requests, cleanup)
	if manifest.Config.RearmCheck {
		report.Assertions[1].Result = "fail"
		if observedRearm(manifest, events, requests, start, cleanup) {
			report.Assertions[1].Result = "pass"
		}
	}
	if manifest.Source == "qnx" {
		result := "fail"
		if observedMotion(manifest, events, cleanup) {
			result = "pass"
		}
		report.Assertions = append(report.Assertions, Assertion{Name: "actuator motion samples", Result: result})
	}
	report.checkLimits()
	return report
}

func observedCleanup(events []Event) bool {
	type instance struct {
		role       string
		pid        int32
		generation uint32
	}
	live := make(map[instance]bool)
	roles := make(map[string]bool)
	for _, e := range events {
		process := instance{e.Process, e.PID, e.Generation}
		switch e.Kind {
		case "process_started":
			if live[process] {
				return false
			}
			live[process], roles[e.Process] = true, true
		case "process_exited":
			if !live[process] {
				return false
			}
			delete(live, process)
		}
	}
	return roles["sensor"] && roles["controller"] && roles["actuator"] && len(live) == 0
}

func observedMotion(m Manifest, events []Event, cleanup Event) bool {
	fault := scenarioFault(m.Scenario, events, cleanup)
	stop := findEvent(events, "actuator_stop_ack", cleanup, func(e Event) bool { return e.Request == fault.Request })
	if m.Scenario == "controller-termination" {
		stop = findEvent(events, "watchdog_expired", cleanup, nil)
	}
	var healthyMotion, baselineMotion, protectedStop bool
	for _, e := range events {
		if e.Kind != "actuator_state" || e.Moving == nil || !observedBefore(e, cleanup) {
			continue
		}
		healthyMotion = healthyMotion || (*e.Moving && (fault.Sequence == 0 || observedBefore(e, fault)))
		baselineMotion = baselineMotion || (*e.Moving && fault.Sequence != 0 && observedBefore(fault, e))
		protectedStop = protectedStop || (!*e.Moving && sameProcess(stop, e) && observedBefore(stop, e))
	}
	if m.Scenario == "healthy" {
		return healthyMotion
	}
	if m.Profile == "baseline" {
		return healthyMotion && baselineMotion
	}
	return healthyMotion && protectedStop
}

func observedBefore(event, limit Event) bool {
	return event.Sequence != 0 && (event.MonotonicNS < limit.MonotonicNS ||
		(event.MonotonicNS == limit.MonotonicNS && event.Sequence < limit.Sequence))
}

func measure(manifest Manifest, events []Event, requests map[uint32]*requestTrace, cleanup Event) (Metrics, string) {
	deadlines := new(Deadlines)
	metrics := Metrics{Deadlines: deadlines}
	var successful []uint64
	var fault *requestTrace
	var faultCount, timeouts, stops int
	budget := uint64(manifest.Config.DeadlineMS) * nsPerMS
	for _, request := range requests {
		if !observedBefore(request.started, cleanup) {
			continue
		}
		if observedBefore(request.fault, cleanup) {
			fault, faultCount = request, faultCount+1
		}
		if observedBefore(request.stopped, cleanup) {
			stops++
		}
		if !observedBefore(request.result, cleanup) {
			if cleanup.MonotonicNS-request.started.MonotonicNS >= budget {
				deadlines.Observed++
				deadlines.Misses++
			} else {
				deadlines.Unknown++
			}
			continue
		}
		deadlines.Observed++
		elapsed := request.result.MonotonicNS - request.started.MonotonicNS
		if request.result.Kind == "request_timeout" {
			timeouts++
		}
		if request.result.Kind != "sensor_reply" {
			deadlines.Misses++
		} else {
			successful = append(successful, elapsed)
			if elapsed > budget {
				deadlines.Misses++
			}
		}
	}
	metrics.RequestLatency = SummarizeLatencies(successful)
	if manifest.Scenario == "healthy" {
		if manifest.Profile == "watchdog" && (findEvent(events, "lease_granted", cleanup, nil).Sequence == 0 ||
			findEvent(events, "watchdog_expired", cleanup, nil).Sequence != 0) {
			return metrics, "fail"
		}
		if len(successful) > 0 && deadlines.Misses == 0 && faultCount == 0 && stops == 0 && cleanup.Reason == "completed" {
			return metrics, "pass"
		}
		return metrics, "fail"
	}
	if manifest.Scenario != "delayed-reply" {
		return measureExtended(manifest, events, requests, cleanup, metrics)
	}
	if faultCount != 1 || fault.received.Sequence == 0 || fault.received.MonotonicNS > fault.fault.MonotonicNS ||
		!sameProcess(fault.received, fault.fault) {
		return metrics, "fail"
	}
	if manifest.Profile == "baseline" {
		if cleanup.Reason == "harness_timeout" && !observedBefore(fault.result, cleanup) &&
			cleanup.MonotonicNS-fault.started.MonotonicNS >= budget && timeouts == 0 && stops == 0 {
			return metrics, "pass"
		}
		return metrics, "fail"
	}
	measured, result := measureApplicationStop(metrics, fault, fault.fault, "request_timeout", cleanup)
	if result == "pass" && manifest.Profile == "watchdog" && manifest.Config.SensorTimeoutMS > manifest.Config.LeaseMS {
		elapsed, overrun, ok := observedWatchdogWhileBlocked(events, requests, fault, uint64(manifest.Config.LeaseMS)*nsPerMS)
		if !ok {
			return measured, "fail"
		}
		measured.FaultToMotionStop, measured.WatchdogOverrun = &elapsed, &overrun
	}
	return measured, result
}

func measureApplicationStop(metrics Metrics, request *requestTrace, fault Event, resultKind string, cleanup Event) (Metrics, string) {
	if request.result.Kind != resultKind || !observedBefore(request.result, cleanup) ||
		!observedBefore(fault, request.result) {
		return metrics, "fail"
	}
	detection := request.result.MonotonicNS - fault.MonotonicNS
	metrics.FaultToDetection = &detection
	if !observedBefore(request.stopped, cleanup) || !observedBefore(request.result, request.stop) ||
		!observedBefore(request.stop, request.stopped) {
		return metrics, "fail"
	}
	stop := request.stopped.MonotonicNS - request.result.MonotonicNS
	total := request.stopped.MonotonicNS - fault.MonotonicNS
	metrics.DetectionToStop, metrics.FaultToStop = &stop, &total
	if sameProcess(request.transition, request.stopped) && observedBefore(request.stop, request.transition) &&
		observedBefore(request.transition, request.stopped) {
		motion := request.transition.MonotonicNS - fault.MonotonicNS
		metrics.FaultToMotionStop = &motion
	}
	if observedBefore(request.ready, cleanup) && request.ready.MonotonicNS >= request.stopped.MonotonicNS {
		recovery := request.ready.MonotonicNS - request.result.MonotonicNS
		metrics.Recovery = &recovery
	}
	return metrics, "pass"
}

// SummarizeLatencies sorts samples in place and uses nearest-rank percentiles.
func SummarizeLatencies(samples []uint64) *Latency {
	n := len(samples)
	if n == 0 {
		return nil
	}
	sort.Slice(samples, func(i, j int) bool { return samples[i] < samples[j] })
	return &Latency{n, samples[0], samples[(n-1)/2], samples[(95*n+99)/100-1], samples[n-1]}
}
