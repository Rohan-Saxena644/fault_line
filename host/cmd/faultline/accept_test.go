package main

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"faultline/internal/evidence"
)

func TestSummarizeRetainsFailuresOutsideTimingDistribution(t *testing.T) {
	caseUnderTest := acceptanceCase{Name: "protected-delay"}
	fast, slow, failed := uint64(71), uint64(97), uint64(512)
	trials := []trial{
		{Case: caseUnderTest, Complete: true, Metrics: &evidence.Metrics{FaultToStop: &slow, Deadlines: &evidence.Deadlines{Observed: 3, Misses: 1}}},
		{Case: caseUnderTest, Complete: true, Metrics: &evidence.Metrics{FaultToStop: &fast, Deadlines: &evidence.Deadlines{Observed: 2, Unknown: 1}}},
		{Case: caseUnderTest, Complete: true, Error: "assertion failed", Metrics: &evidence.Metrics{FaultToStop: &failed}},
		{Case: caseUnderTest, Error: "events dropped"},
		{Case: acceptanceCase{Name: "baseline-delay"}, Complete: true, Metrics: &evidence.Metrics{}},
	}
	summary := summarize(caseUnderTest, trials)
	if summary.Attempts != 4 || summary.Complete != 3 || summary.Passed != 2 || summary.FaultToStop == nil {
		t.Fatalf("unexpected counts: %+v", summary)
	}
	if want := (evidence.Latency{Samples: 2, MinNS: fast, P50NS: fast, P95NS: slow, MaxNS: slow}); *summary.FaultToStop != want {
		t.Errorf("unexpected distribution: %+v", summary.FaultToStop)
	}
	if want := (evidence.Deadlines{Observed: 5, Misses: 1, Unknown: 1}); summary.Deadlines == nil || *summary.Deadlines != want {
		t.Errorf("unexpected deadlines: %+v", summary.Deadlines)
	}
	if summary.Recovery != nil || summary.DetectionToStop != nil {
		t.Fatal("missing samples were treated as measurements")
	}
}

func TestAcceptanceWritesReportWhenTargetIsUnavailable(t *testing.T) {
	tools := t.TempDir()
	if err := os.WriteFile(filepath.Join(tools, "ssh"), []byte("#!/bin/sh\nexit 7\n"), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", tools+string(os.PathListSeparator)+os.Getenv("PATH"))
	root := t.TempDir()
	probe := filepath.Join(t.TempDir(), "probe.txt")
	const transcript = "Synthetic IPC probe transcript for acceptance packaging\n"
	if err := os.WriteFile(probe, []byte(transcript), 0600); err != nil {
		t.Fatal(err)
	}
	if err := accept(context.Background(), []string{"-ssh", "fixture", "-out", root, "-revision", "test", "-repeat", "5", "-probe-transcript", probe}); err == nil {
		t.Fatal("missing target was reported as a successful acceptance suite")
	}
	files, err := filepath.Glob(filepath.Join(root, "acceptance-*", "acceptance.json"))
	if err != nil || len(files) != 1 {
		t.Fatalf("expected one acceptance report, got %v (%v)", files, err)
	}
	data, err := os.ReadFile(files[0])
	if err != nil {
		t.Fatal(err)
	}
	var report struct {
		RequestedPairs  int     `json:"requested_pairs"`
		ProbeTranscript string  `json:"probe_transcript"`
		Trials          []trial `json:"trials"`
	}
	if err := json.Unmarshal(data, &report); err != nil || report.RequestedPairs != 5 || len(report.Trials) != 1 {
		t.Fatalf("unexpected attempt count: %+v (%v)", report, err)
	}
	if probe := report.Trials[0]; probe.Case.Name != "healthy" || probe.Complete || probe.Metrics != nil || probe.Error == "" {
		t.Fatalf("unexpected missing-target trial: %+v", probe)
	}
	if report.ProbeTranscript != "ipc-probe.txt" {
		t.Fatalf("unexpected transcript reference: %s", report.ProbeTranscript)
	}
	copy, err := os.ReadFile(filepath.Join(filepath.Dir(files[0]), report.ProbeTranscript))
	if err != nil || string(copy) != transcript {
		t.Fatalf("transcript copy differed from source: %v", err)
	}
}
