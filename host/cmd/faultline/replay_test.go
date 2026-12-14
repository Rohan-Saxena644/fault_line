package main

import (
	"bytes"
	"encoding/json"
	"os"
	"strings"
	"testing"

	"faultline/internal/evidence"
)

func TestReplayRecalculatesDurationsAndRejectsDuplicateSequences(t *testing.T) {
	data, err := os.ReadFile("../../../web/src/fixture.json")
	if err != nil {
		t.Fatal(err)
	}
	var saved evidence.Report
	if err := json.Unmarshal(data, &saved); err != nil {
		t.Fatal(err)
	}
	read := func() (evidence.Report, error) {
		raw, err := json.Marshal(saved)
		if err != nil {
			t.Fatal(err)
		}
		return evidence.ReadReplay(bytes.NewReader(raw))
	}
	saved.Metrics = evidence.Metrics{}
	replayed, err := read()
	if err != nil || !replayed.Complete || replayed.Metrics.FaultToMotionStop == nil ||
		*replayed.Metrics.FaultToMotionStop != 178000000 {
		t.Fatalf("failed to reconstruct watchdog timing: %v, %+v", err, replayed.Metrics)
	}
	saved.Events[1].Sequence = saved.Events[0].Sequence
	if _, err := read(); err == nil {
		t.Fatal("duplicate event sequence accepted")
	}
}

func TestReplaySelectsActualSamplesAndPreservesCaptureIssues(t *testing.T) {
	data, err := os.ReadFile("../../../web/src/fixture.json")
	if err != nil {
		t.Fatal(err)
	}
	report, err := evidence.ReadReplay(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	var output bytes.Buffer
	err = inspectReport(report, strings.NewReader("21\n22\ns\nq\n"), &output, true)
	if err != nil {
		t.Fatal(err)
	}
	frames := strings.Split(output.String(), "\033[2J\033[H")
	if len(frames) != 5 || !strings.Contains(frames[1], "SYNTHETIC FIXTURE") ||
		!strings.Contains(frames[2], "MOVING  552 mm") || !strings.Contains(frames[3], "STOPPED  621 mm") ||
		!strings.Contains(frames[4], "178.000 ms") {
		t.Fatalf("wrong replay state: %s", output.String())
	}
	report.Complete = false
	report.Issues = []string{"collector failure"}
	raw, err := json.Marshal(report)
	if err != nil {
		t.Fatal(err)
	}
	incomplete, err := evidence.ReadReplay(bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	output.Reset()
	if err := inspectReport(incomplete, strings.NewReader(""), &output, false); err != nil {
		t.Fatal(err)
	}
	if incomplete.Complete || strings.Contains(output.String(), "178.000 ms") ||
		!strings.Contains(output.String(), "UNKNOWN") || strings.Contains(output.String(), "\033") {
		t.Fatal("unreliable timing or terminal control in plain summary")
	}
	report.Events[0].RunID = "other-run"
	raw, err = json.Marshal(report)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := evidence.ReadReplay(bytes.NewReader(raw)); err == nil {
		t.Fatal("foreign event accepted")
	}
}
