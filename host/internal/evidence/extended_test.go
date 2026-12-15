package evidence

import (
	"bytes"
	"encoding/json"
	"testing"
)

const phaseBFixtureID = "phase-b-fixture"

func eventAt(kind, role string, ms uint64, request uint32) Event {
	pids := map[string]int32{"supervisor": 1, "sensor": 2, "controller": 3, "actuator": 4}
	return Event{Kind: kind, Process: role, PID: pids[role], Generation: 1, RunID: phaseBFixtureID,
		MonotonicNS: ms * nsPerMS, Request: request}
}

func readingAt(e Event, generation, sequence uint32, sampleMS uint64) Event {
	e.PositionMM = new(uint32)
	e.ReadingGen, e.ReadingSeq, e.SampledAt = generation, sequence, sampleMS*nsPerMS
	return e
}

func motionAt(e Event, moving bool) Event {
	e.PositionMM, e.Moving = new(uint32), &moving
	return e
}

func termination(e Event, pid int32) Event {
	e.TargetPID, e.Signal = pid, 9
	return e
}

func signalExit(e Event) Event {
	e.Signal = 9
	return e
}

func leaseUntil(e Event, ms uint64) Event {
	e.LeaseDeadline = ms * nsPerMS
	return e
}

func restarted(e Event) Event {
	e.PID, e.Generation = 5, 2
	return e
}

func phaseBReport(t *testing.T, manifest Manifest, events []Event, cutoff uint64) Report {
	t.Helper()
	cleanup := eventAt("cleanup_started", "supervisor", cutoff, 0)
	cleanup.Reason = "harness_timeout"
	end := eventAt("run_ended", "supervisor", cutoff+5, 0)
	end.DroppedEvents = new(uint32)
	trace := append(append([]Event{}, events...), cleanup, end)
	encoded := new(bytes.Buffer)
	encoder := json.NewEncoder(encoded)
	for i, row := range trace {
		row.Sequence = uint32(i + 1)
		if err := encoder.Encode(row); err != nil {
			t.Fatal(err)
		}
	}
	decoded, err := ReadEvents(encoded, manifest.RunID)
	if err != nil {
		t.Fatal(err)
	}
	return Analyze(manifest, decoded)
}

func TestWatchdogControllerTermination(t *testing.T) {
	manifest := Manifest{Schema: 1, RunID: phaseBFixtureID, Source: "fixture", Scenario: "controller-termination", Profile: "watchdog",
		Config: Config{DeadlineMS: 80, SensorTimeoutMS: 80, RunLimitMS: 1000, LeaseMS: 350}}
	grant := leaseUntil(readingAt(eventAt("lease_granted", "actuator", 203, 1), 1, 1, 201), 551)
	grant.PositionMM = nil
	events := []Event{
		eventAt("run_started", "supervisor", 100, 0),
		eventAt("sensor_request", "controller", 200, 1),
		eventAt("request_received", "sensor", 201, 1),
		readingAt(eventAt("sensor_reply", "controller", 202, 1), 1, 1, 201),
		grant,
		motionAt(eventAt("actuator_state", "actuator", 204, 0), true),
		termination(eventAt("controller_terminated", "supervisor", 240, 1), 3),
		signalExit(eventAt("process_exited", "controller", 241, 0)),
		leaseUntil(eventAt("watchdog_expired", "actuator", 553, 1), 551),
		motionAt(eventAt("actuator_state", "actuator", 554, 0), false),
	}
	report := phaseBReport(t, manifest, events, 1000)
	if !report.Complete || report.Assertions[0].Result != "pass" {
		t.Fatalf("valid watchdog trace failed: %+v %v", report.Assertions, report.Issues)
	}
	m := report.Metrics
	if m.FaultToMotionStop == nil || *m.FaultToMotionStop != 313*nsPerMS ||
		m.WatchdogOverrun == nil || *m.WatchdogOverrun != 2*nsPerMS || m.FaultToStop != nil {
		t.Fatalf("incorrect watchdog metrics: %+v", m)
	}
	for _, broken := range []struct {
		name    string
		cutoff  uint64
		index   int
		replace Event
	}{
		{"stop after cleanup", 552, 9, motionAt(eventAt("actuator_state", "actuator", 554, 0), false)},
		{"unrelated controller", 1000, 6, termination(eventAt("controller_terminated", "supervisor", 240, 1), 5)},
		{"motion resumed", 1000, 9, motionAt(eventAt("actuator_state", "actuator", 554, 0), true)},
		{"expiry before deadline", 1000, 8, leaseUntil(eventAt("watchdog_expired", "actuator", 550, 1), 551)},
	} {
		t.Run(broken.name, func(t *testing.T) {
			altered := append([]Event(nil), events...)
			altered[broken.index] = broken.replace
			report := phaseBReport(t, manifest, altered, broken.cutoff)
			if !report.Complete || report.Assertions[0].Result != "fail" || report.Metrics.FaultToMotionStop != nil {
				t.Fatalf("invalid watchdog trace yielded a stop: %+v", report)
			}
		})
	}
}

func TestDelayedReceiveRequiresSendState(t *testing.T) {
	manifest := Manifest{Schema: 1, RunID: phaseBFixtureID, Source: "fixture", Scenario: "delayed-receive", Profile: "protected",
		Config: Config{DeadlineMS: 80, SensorTimeoutMS: 80, RunLimitMS: 1500, SensorDelayMS: 700}}
	events := []Event{
		eventAt("run_started", "supervisor", 100, 0),
		eventAt("receive_paused", "sensor", 200, 4),
		eventAt("sensor_request", "controller", 300, 4),
		eventAt("request_timeout", "controller", 380, 4),
		eventAt("stop_request", "controller", 382, 4),
		eventAt("actuator_stopped", "actuator", 383, 4),
		eventAt("actuator_stop_ack", "actuator", 384, 4),
		eventAt("receive_resumed", "sensor", 900, 4),
	}
	report := phaseBReport(t, manifest, events, 1000)
	if report.Wait == nil || report.Wait.Phase != "SEND" || report.Wait.Request != 4 || report.Wait.Flag != "_NTO_TIMEOUT_SEND" {
		t.Fatalf("expected receive pause across timeout, got %+v", report.Wait)
	}
	if report.Assertions[0].Result != "pass" || report.Metrics.FaultToMotionStop == nil || *report.Metrics.FaultToMotionStop != 183*nsPerMS {
		t.Fatalf("valid SEND trace failed: %+v", report)
	}
	events = append(events, eventAt("request_received", "sensor", 330, 4))
	report = phaseBReport(t, manifest, events, 1000)
	if report.Wait != nil || report.Assertions[0].Result != "fail" {
		t.Fatal("trace proved reception for a request supposed to remain SEND-blocked")
	}
}

func TestWatchdogStopsWhileControllerIsAwaitingReply(t *testing.T) {
	manifest := Manifest{Schema: 1, RunID: phaseBFixtureID, Source: "fixture", Scenario: "delayed-reply", Profile: "watchdog",
		Config: Config{DeadlineMS: 80, SensorTimeoutMS: 800, RunLimitMS: 1500, SensorDelayMS: 2000, LeaseMS: 350}}
	grant := leaseUntil(readingAt(eventAt("lease_granted", "actuator", 203, 1), 1, 1, 201), 551)
	grant.PositionMM = nil
	events := []Event{
		eventAt("run_started", "supervisor", 100, 0),
		eventAt("sensor_request", "controller", 200, 1),
		eventAt("request_received", "sensor", 201, 1),
		readingAt(eventAt("sensor_reply", "controller", 202, 1), 1, 1, 201),
		grant,
		motionAt(eventAt("actuator_state", "actuator", 204, 0), true),
		eventAt("sensor_request", "controller", 300, 2),
		eventAt("request_received", "sensor", 301, 2),
		eventAt("fault_applied", "sensor", 302, 2),
		leaseUntil(eventAt("watchdog_expired", "actuator", 553, 1), 551),
		motionAt(eventAt("actuator_state", "actuator", 554, 0), false),
		eventAt("request_timeout", "controller", 1100, 2),
		eventAt("stop_request", "controller", 1101, 2),
		eventAt("actuator_stop_ack", "actuator", 1102, 2),
	}
	report := phaseBReport(t, manifest, events, 1500)
	if report.Assertions[0].Result != "pass" || report.Metrics.FaultToMotionStop == nil ||
		*report.Metrics.FaultToMotionStop != 251*nsPerMS || report.Metrics.FaultToStop == nil ||
		*report.Metrics.FaultToStop != 800*nsPerMS {
		t.Fatalf("watchdog transition and application acknowledgment were not distinguished: %+v", report)
	}
	events[9].MonotonicNS = 1103 * nsPerMS
	if late := phaseBReport(t, manifest, events, 1500); late.Assertions[0].Result != "fail" || late.Metrics.FaultToMotionStop != nil {
		t.Fatal("watchdog expiry after the controller returned counted as an independent stop")
	}
}

func TestRestartAndStaleReadingStayStoppedUntilRearm(t *testing.T) {
	for _, scenario := range []string{"sensor-termination", "stale-reading"} {
		t.Run(scenario, func(t *testing.T) {
			manifest := Manifest{Schema: 1, RunID: phaseBFixtureID, Source: "fixture", Scenario: scenario, Profile: "protected",
				Config: Config{DeadlineMS: 80, SensorTimeoutMS: 80, RunLimitMS: 2200, RearmCheck: true}}
			connected := eventAt("sensor_connected", "controller", 551, 3)
			connected.ReadingGen = 2
			unavailable := eventAt("sensor_unavailable", "controller", 207, 2)
			unavailable.IPCError = "ESRCH"
			events := []Event{
				eventAt("run_started", "supervisor", 100, 0),
				eventAt("sensor_request", "controller", 130, 1),
				readingAt(eventAt("sensor_reply", "controller", 132, 1), 1, 1, 131),
				eventAt("sensor_request", "controller", 200, 2),
				eventAt("request_received", "sensor", 201, 2),
				eventAt("fault_applied", "sensor", 202, 2),
				termination(eventAt("sensor_terminated", "supervisor", 205, 2), 2),
				signalExit(eventAt("process_exited", "sensor", 206, 0)),
				unavailable,
				eventAt("stop_request", "controller", 208, 2),
				eventAt("actuator_stopped", "actuator", 209, 2),
				eventAt("actuator_stop_ack", "actuator", 210, 2),
				motionAt(eventAt("actuator_state", "actuator", 211, 0), false),
				eventAt("rearm_rejected", "supervisor", 220, 2),
				restarted(eventAt("process_started", "sensor", 505, 0)),
				restarted(eventAt("process_ready", "sensor", 506, 0)),
				eventAt("sensor_request", "controller", 550, 3),
				connected,
			}
			if scenario == "stale-reading" {
				events = append(events, readingAt(restarted(eventAt("stale_sent", "sensor", 553, 3)), 1, 1, 131),
					readingAt(eventAt("stale_rejected", "controller", 554, 3), 1, 1, 131),
					eventAt("sensor_request", "controller", 600, 4))
			} else {
				events = append(events, readingAt(eventAt("sensor_reply", "controller", 552, 3), 2, 1, 551),
					eventAt("sensor_request", "controller", 600, 4))
			}
			events = append(events,
				readingAt(eventAt("sensor_reply", "controller", 602, 4), 2, 2, 601),
				eventAt("ready_to_rearm", "controller", 603, 2),
				motionAt(eventAt("actuator_state", "actuator", 1003, 0), false),
				eventAt("rearm_accepted", "supervisor", 1004, 2),
				eventAt("sensor_request", "controller", 1008, 5),
				readingAt(eventAt("sensor_reply", "controller", 1009, 5), 2, 3, 1008),
				eventAt("rearmed", "controller", 1010, 2),
				motionAt(eventAt("actuator_state", "actuator", 1011, 0), true))
			report := phaseBReport(t, manifest, events, 1500)
			if !report.Complete || report.Assertions[0].Result != "pass" || report.Assertions[1].Result != "pass" {
				t.Fatalf("restart or rearm proof failed: %+v %v", report.Assertions, report.Issues)
			}
			if scenario == "stale-reading" {
				events[18].SampledAt--
				if bad := phaseBReport(t, manifest, events, 1500); bad.Assertions[0].Result != "fail" {
					t.Fatal("accepted an obsolete payload that did not match the saved reading")
				}
			}
		})
	}
}
