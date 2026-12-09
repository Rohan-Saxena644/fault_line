package evidence

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
)

func fixtureManifest(profile string) Manifest {
	var timeout uint32
	if profile == "protected" {
		timeout = 80
	}
	return Manifest{
		Schema:   1,
		RunID:    "test-run",
		Source:   "fixture",
		Scenario: "delayed-reply",
		Profile:  profile,
		Config:   Config{DeadlineMS: 80, RunLimitMS: 1500, SensorDelayMS: 2000, SensorTimeoutMS: timeout},
	}
}

func fixtureEvents(profile string) []Event {
	var events []Event
	add := func(process, kind string, ms uint64, id uint32) {
		pids := map[string]int32{"supervisor": 1, "sensor": 2, "controller": 3, "actuator": 4}
		events = append(events, Event{
			RunID: "test-run", Process: process, Kind: kind, MonotonicNS: ms * nsPerMS, Request: id,
			PID: pids[process], Generation: 1, Sequence: uint32(len(events) + 1),
		})
	}
	add("supervisor", "run_started", 1000, 0)
	add("controller", "sensor_request", 1100, 1)
	add("sensor", "request_received", 1101, 1)
	add("controller", "sensor_reply", 1104, 1)
	add("controller", "sensor_request", 1200, 2)
	add("sensor", "request_received", 1201, 2)
	if profile == "protected" {
		// The supervisor forwards these two process records out of target timestamp order.
		add("controller", "request_timeout", 1282, 2)
		add("sensor", "fault_applied", 1201, 2)
		add("controller", "stop_request", 1283, 2)
		add("actuator", "actuator_stop_ack", 1284, 2)
		add("controller", "ready_to_rearm", 2400, 2)
	} else {
		add("sensor", "fault_applied", 1201, 2)
	}
	add("supervisor", "cleanup_started", 2500, 0)
	events[len(events)-1].Reason = "harness_timeout"
	add("supervisor", "run_ended", 2502, 0)
	events[len(events)-1].DroppedEvents = new(uint32)
	return events
}

func TestMeasureProtected(t *testing.T) {
	manifest := fixtureManifest("protected")
	events := fixtureEvents("protected")
	report := Analyze(manifest, events)
	if !report.Complete || report.Assertions[0].Result != "pass" {
		t.Fatalf("unexpected trace status: %+v", report)
	}
	if report.Events[6].Kind != "request_timeout" || report.Events[7].Kind != "fault_applied" {
		t.Fatal("report changed the original arrival order")
	}
	metrics := report.Metrics
	for label, value := range map[string]struct {
		got  *uint64
		want uint64
	}{
		"fault to detection": {metrics.FaultToDetection, 81 * nsPerMS},
		"detection to stop":  {metrics.DetectionToStop, 2 * nsPerMS},
		"fault to stop":      {metrics.FaultToStop, 83 * nsPerMS},
		"recovery":           {metrics.Recovery, 1118 * nsPerMS},
	} {
		if value.got == nil || *value.got != value.want {
			t.Errorf("%s is missing or differs from %d ns", label, value.want)
		}
	}
	if want := (Latency{1, 4 * nsPerMS, 4 * nsPerMS, 4 * nsPerMS, 4 * nsPerMS}); metrics.RequestLatency == nil || *metrics.RequestLatency != want {
		t.Errorf("unexpected request latency: %+v", metrics.RequestLatency)
	}
	if metrics.Deadlines == nil || *metrics.Deadlines != (Deadlines{Observed: 2, Misses: 1}) {
		t.Errorf("unexpected deadlines: %+v", metrics.Deadlines)
	}
}

func TestBaselineCleanupDoesNotCountAsStop(t *testing.T) {
	manifest := fixtureManifest("baseline")
	trace := fixtureEvents("baseline")
	report := Analyze(manifest, trace)
	if !report.Complete || report.Assertions[0].Result != "pass" || report.Metrics.Deadlines.Misses != 1 {
		t.Fatalf("unexpected baseline result: %+v", report)
	}
	if report.Metrics.FaultToDetection != nil || report.Metrics.FaultToStop != nil {
		t.Fatal("harness ended the run without an observed detection or stop")
	}
	trace[len(trace)-2].Reason = "user_stop"
	if manual := Analyze(manifest, trace); manual.Assertions[0].Result != "fail" {
		t.Fatal("manual stop counted as a successful bounded baseline")
	}
}

func TestPartialTraceSuppressesMetrics(t *testing.T) {
	manifest := fixtureManifest("protected")
	for name, change := range map[string]func([]Event) []Event{
		"missing end":  func(trace []Event) []Event { return trace[:len(trace)-1] },
		"sequence gap": func(trace []Event) []Event { return append(trace[:7], trace[8:]...) },
		"dropped events": func(trace []Event) []Event {
			*trace[len(trace)-1].DroppedEvents = 2
			return trace
		},
		"wrong controller instance": func(trace []Event) []Event {
			trace[6].Generation++
			return trace
		},
	} {
		t.Run(name, func(t *testing.T) {
			trace := change(fixtureEvents("protected"))
			report := Analyze(manifest, trace)
			if report.Complete || len(report.Issues) == 0 || report.Assertions[0].Result != "unknown" || report.Metrics != (Metrics{}) {
				t.Fatalf("incomplete report claimed results: %+v", report)
			}
			if len(report.Events) != len(trace) {
				t.Fatal("report discarded evidence for an incomplete run")
			}
		})
	}
}

func TestAckAfterCleanupDoesNotCountAsStop(t *testing.T) {
	trace := fixtureEvents("protected")
	trace[9].MonotonicNS = 2501 * nsPerMS
	report := Analyze(fixtureManifest("protected"), trace)
	if !report.Complete || report.Assertions[0].Result != "fail" || report.Metrics.FaultToDetection == nil || report.Metrics.FaultToStop != nil {
		t.Fatalf("unexpected result for acknowledgement after cleanup: %+v", report)
	}
}

func TestEventReader(t *testing.T) {
	trace := fixtureEvents("protected")
	var input bytes.Buffer
	encoder := json.NewEncoder(&input)
	for _, event := range trace {
		if err := encoder.Encode(event); err != nil {
			t.Fatal(err)
		}
	}
	if decoded, err := ReadEvents(bytes.NewReader(input.Bytes()), "test-run"); err != nil || len(decoded) != len(trace) {
		t.Fatalf("valid trace rejected: %v", err)
	}
	for name, invalid := range map[string]string{
		"repeat sequence": strings.Replace(input.String(), `"seq":2,`, `"seq":1,`, 1),
		"other run":       strings.Replace(input.String(), "test-run", "other-run", 1),
		"wrong lane":      strings.Replace(input.String(), `"process":"sensor"`, `"process":"actuator"`, 1),
		"unknown field":   strings.Replace(input.String(), `"seq":1,`, `"seq":1,"value":0,`, 1),
		"oversize record": strings.Repeat("x", maxEventBytes+1),
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := ReadEvents(strings.NewReader(invalid), "test-run"); err == nil {
				t.Fatal("invalid trace was accepted")
			}
		})
	}
}
