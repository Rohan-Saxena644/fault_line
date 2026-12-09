package runner

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"faultline/internal/evidence"
)

func fixtureSSH(t *testing.T) Connection {
	t.Helper()
	directory := t.TempDir()
	const script = `#!/bin/sh
for arg do remote=$arg; done
set -- $remote
if [ "$3" = identify ]; then
    printf '%s\n' '{"os":"QNX","release":"8.0.0","arch":"x86_64"}'
    exit
fi
[ "$3" = run ] || exit 2
id=$4
event() {
    printf '{"run_id":"%s","seq":%s,"mono_ns":%s000000,"process":"%s","pid":%s,"generation":1,"kind":"%s"%s}\n' \
        "$id" "$1" "$2" "$3" "$4" "$5" "${6:-}"
}
event 1 1 supervisor 11 run_started
event 2 2 actuator 12 process_started
event 3 3 sensor 13 process_started
event 4 4 controller 14 process_started
event 5 6 controller 14 sensor_request ',"request_id":1'
event 6 7 sensor 13 request_received ',"request_id":1'
event 7 8 controller 14 sensor_reply ',"request_id":1,"position_mm":25,"reading_seq":1,"reading_generation":1'
event 8 9 actuator 12 actuator_state ',"position_mm":0,"moving":true'
if [ "${FAULTLINE_TEST_REARM:-}" = 1 ]; then
    event 9 10 controller 14 sensor_request ',"request_id":2'
    event 10 11 sensor 13 request_received ',"request_id":2'
    event 11 12 sensor 13 fault_applied ',"request_id":2'
    event 12 90 controller 14 request_timeout ',"request_id":2'
    event 13 91 controller 14 stop_request ',"request_id":2'
    event 14 92 actuator 12 actuator_stop_ack ',"request_id":2'
    IFS= read -r early
    [ "$early" = rearm ] || exit 3
    event 15 100 supervisor 11 rearm_rejected ',"request_id":2'
    event 16 101 actuator 12 actuator_state ',"position_mm":1,"moving":false'
    event 17 2012 sensor 13 late_reply ',"request_id":2'
    event 18 2050 controller 14 sensor_request ',"request_id":3'
    event 19 2051 sensor 13 request_received ',"request_id":3'
    event 20 2052 controller 14 sensor_reply ',"request_id":3,"position_mm":75,"reading_seq":3,"reading_generation":1'
    event 21 2053 controller 14 ready_to_rearm ',"request_id":2'
    event 22 2253 actuator 12 actuator_state ',"position_mm":1,"moving":false'
    event 23 2453 actuator 12 actuator_state ',"position_mm":1,"moving":false'
    IFS= read -r ready
    [ "$ready" = rearm ] || exit 4
    event 24 2454 supervisor 11 rearm_accepted ',"request_id":2'
    event 25 2460 controller 14 sensor_request ',"request_id":4'
    event 26 2461 sensor 13 request_received ',"request_id":4'
    event 27 2462 controller 14 sensor_reply ',"request_id":4,"position_mm":100,"reading_seq":4,"reading_generation":1'
    event 28 2463 controller 14 rearmed ',"request_id":2'
    event 29 2464 actuator 12 actuator_state ',"position_mm":1,"moving":true'
    event 30 5001 supervisor 11 cleanup_started ',"reason":"harness_timeout"'
    event 31 5002 controller 14 process_exited
    event 32 5003 sensor 13 process_exited
    event 33 5004 actuator 12 process_exited
    event 34 5005 supervisor 11 run_ended ',"dropped_events":0'
    exit
fi
event 9 10 supervisor 11 cleanup_started ',"reason":"completed"'
event 10 11 controller 14 process_exited
event 11 12 sensor 13 process_exited
event 12 13 actuator 12 process_exited
if [ "${FAULTLINE_TEST_TRUNCATE:-}" = 1 ]; then
    printf '{"run_id":"%s","seq":13,' "$id"
else
    event 13 14 supervisor 11 run_ended ',"dropped_events":0'
fi
`
	if err := os.WriteFile(filepath.Join(directory, "ssh"), []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", directory+string(os.PathListSeparator)+os.Getenv("PATH"))
	return Connection{Destination: "qnxuser@fixture", Port: 2222, Agent: "/tmp/faultline-target"}
}

func TestRunCollectsEvidence(t *testing.T) {
	conn := fixtureSSH(t)
	options := Options{Directory: t.TempDir(), Scenario: "healthy", Profile: "protected", Config: Defaults("healthy", "protected")}
	result, err := Run(context.Background(), conn, options)
	if err != nil {
		t.Fatal(err)
	}
	if err := Failure(result.Report); err != nil {
		t.Fatal(err)
	}
	if result.Report.Metrics.RequestLatency.Samples != 1 || result.Report.Metrics.RequestLatency.P50NS != 2000000 {
		t.Fatalf("unexpected latency: %+v", result.Report.Metrics.RequestLatency)
	}
	for _, name := range []string{"manifest.json", "events.ndjson", "receipts.ndjson", "report.json"} {
		data, err := os.ReadFile(filepath.Join(result.Directory, name))
		if err != nil || len(data) == 0 {
			t.Fatalf("missing %s: %v", name, err)
		}
		if strings.Contains(string(data), "received_at") != (name == "receipts.ndjson") {
			t.Fatalf("unexpected receipt clock in %s", name)
		}
	}
}

func TestRunRetainsTruncatedTrace(t *testing.T) {
	conn := fixtureSSH(t)
	t.Setenv("FAULTLINE_TEST_TRUNCATE", "1")
	result, err := Run(context.Background(), conn, Options{
		Directory: t.TempDir(), Scenario: "healthy", Profile: "protected", Config: Defaults("healthy", "protected"),
	})
	if err != nil {
		t.Fatal(err)
	}
	if result.Report.Complete || result.Report.Metrics.RequestLatency != nil || len(result.Report.Events) != 12 {
		t.Fatalf("truncated capture was not retained as incomplete: %+v", result.Report)
	}
	raw, err := os.ReadFile(filepath.Join(result.Directory, "events.ndjson"))
	if err != nil || !strings.HasSuffix(string(raw), `"seq":13,`) {
		t.Fatalf("truncated record was lost: %v", err)
	}
}

func TestRearmAcceptanceOverSSH(t *testing.T) {
	conn := fixtureSSH(t)
	t.Setenv("FAULTLINE_TEST_REARM", "1")
	config := Defaults("delayed-reply", "protected")
	config.RunLimitMS, config.RearmCheck = 5000, true
	result, err := Run(context.Background(), conn, Options{Directory: t.TempDir(), Scenario: "delayed-reply", Profile: "protected", Config: config})
	if err != nil {
		t.Fatal(err)
	}
	if err := Failure(result.Report); err != nil {
		t.Fatal(err)
	}
	if result.Report.Metrics.Recovery == nil || *result.Report.Metrics.Recovery != 1963000000 {
		t.Fatalf("unexpected recovery metric: %+v", result.Report.Metrics)
	}
	for _, change := range []struct {
		name   string
		index  int
		mutate func(event *evidence.Event)
	}{
		{"early motion", 22, func(e *evidence.Event) { moving := true; e.Moving = &moving }},
		{"obsolete reading", 26, func(e *evidence.Event) { e.ReadingSeq = 3 }},
		{"no accepted command", 23, func(e *evidence.Event) { e.Kind = "rearm_rejected" }},
		{"no late reply", 16, func(e *evidence.Event) { e.Request = 1 }},
	} {
		t.Run(change.name, func(t *testing.T) {
			events := append([]evidence.Event(nil), result.Report.Events...)
			change.mutate(&events[change.index])
			report := evidence.Analyze(result.Report.Manifest, events)
			if !report.Complete || report.Assertions[1].Result != "fail" {
				t.Fatalf("invalid recovery accepted: %+v", report.Assertions)
			}
		})
	}
}

func TestInvalidConnectionArguments(t *testing.T) {
	for _, conn := range []Connection{
		{Destination: "-oProxyCommand", Agent: "/tmp/agent"},
		{Destination: "qnx", Agent: "/tmp/agent;whoami"},
		{Destination: "qnx", Agent: "/tmp/../agent"},
		{Destination: "qnx", Agent: "/tmp/agent", Port: 65536},
	} {
		if _, err := conn.command(context.Background(), "identify"); err == nil {
			t.Errorf("accepted invalid connection options: %+v", conn)
		}
	}
}

func TestCaptureDiagnosticLimit(t *testing.T) {
	var log cappedLog
	if n, err := io.Copy(&log, strings.NewReader(strings.Repeat("x", 32000))); err != nil || n != 32000 {
		t.Fatalf("capture consumed %d bytes: %v", n, err)
	}
	if !log.truncated || log.data.Len() != 8192 {
		t.Fatalf("capture retained %d bytes", log.data.Len())
	}
}
