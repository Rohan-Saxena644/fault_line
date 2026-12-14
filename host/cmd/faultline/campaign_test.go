package main

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"faultline/internal/evidence"
	"faultline/internal/runner"
)

func TestCampaignConfigAndOrdering(t *testing.T) {
	path := filepath.Join("..", "..", "..", "scenarios", "delayed-reply.json")
	plan, err := readCampaign(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := plan.validate(); err != nil {
		t.Fatal(err)
	}
	steps := plan.schedule()
	if len(steps) != 17 || steps[0].Case.Name != "healthy" || steps[5].Case.Name != "baseline" || steps[5].Iteration != 2 {
		t.Fatalf("unexpected order: %+v", steps)
	}
	if err := accept(context.Background(), []string{"-campaign", path, "-plan"}); err != nil {
		t.Fatal(err)
	}
	if err := accept(context.Background(), []string{"-campaign", path, "-repeat", "2", "-plan"}); err == nil {
		t.Fatal("accepted conflicting scheduling flags")
	}
	standard := defaultCampaign(2, true).schedule()
	if len(standard) != 13 || standard[5].Case.Name != "protected-rearm" || !standard[6].RequiresCore {
		t.Fatal("standard suite order or gate changed")
	}
	for _, invalid := range []string{
		`{"schema":1,"cases":[]}`, `{"schema":1,"extra":true}`, `{}` + `{}`, strings.Repeat(" ", 65537),
		`{"schema":1,"cases":[{"name":"test","scenario":"healthy","profile":"protected","repetitions":1,"config":{"deadline_ms":80,"run_limit_ms":1500,"sensor_timeout_ms":80,"assertions":{"unknown":0}}}]}`,
	} {
		bad := filepath.Join(t.TempDir(), "bad.json")
		if err := os.WriteFile(bad, []byte(invalid), 0600); err != nil {
			t.Fatal(err)
		}
		if err := accept(context.Background(), []string{"-campaign", bad, "-plan"}); err == nil {
			t.Fatal("accepted invalid input")
		}
	}
	for _, modify := range []func(*campaign){
		func(p *campaign) { p.Cases[1].Name = p.Cases[0].Name },
		func(p *campaign) { p.Cases[1].Repetitions = 21 },
		func(p *campaign) { p.Cases[1].Config.SensorTimeoutMS = 1 },
		func(p *campaign) { p.Cases[1].Name = "../test" },
		func(p *campaign) { p.Cases[0].Config.RunLimitMS = 60001 },
		func(p *campaign) {
			for i := range p.Cases {
				p.Cases[i].Repetitions = 20
			}
		},
	} {
		bad := defaultCampaign(1, true)
		modify(&bad)
		if bad.validate() == nil {
			t.Fatal("accepted invalid case")
		}
	}
}

func TestCampaignRetainsIncompleteAndSlowAttempts(t *testing.T) {
	dir := t.TempDir()
	c := defaultCampaign(1, false).Cases[2]
	c.Repetitions = 3
	report := campaignReport{Campaign: campaign{Schema: 1, Cases: []acceptanceCase{c}}, Revision: "<script>revision</script>"}
	read := func() campaignReport {
		t.Helper()
		raw, err := os.ReadFile(filepath.Join(dir, "acceptance.json"))
		if err != nil {
			t.Fatal(err)
		}
		var saved campaignReport
		if err := json.Unmarshal(raw, &saved); err != nil {
			t.Fatal(err)
		}
		return saved
	}
	var calls int
	run := func(_ context.Context, _ runner.Connection, o runner.Options) (runner.Result, error) {
		calls++
		saved := read()
		if saved.Attempts != calls || saved.Trials[calls-1].Complete || saved.Trials[calls-1].Run != o.RunID {
			t.Fatal("attempt missing before capture")
		}
		if calls == 3 {
			return runner.Result{}, errors.New("connection failed <script>")
		}
		duration := uint64(calls) * 1000000
		assertion := "pass"
		if calls == 2 {
			assertion = "fail"
		}
		return runner.Result{Directory: filepath.Join(dir, o.RunID), Report: evidence.Report{
			Complete: true, Manifest: evidence.Manifest{Source: "fixture", RunID: o.RunID},
			Assertions: []evidence.Assertion{{Name: "limit", Result: assertion}},
			Metrics:    evidence.Metrics{FaultToMotionStop: &duration},
		}}, nil
	}
	if err := report.execute(context.Background(), runner.Connection{}, runner.Options{Directory: dir}, run); err == nil {
		t.Fatal("failure lost")
	}
	saved := read()
	if saved.Passed != 1 || saved.Failed != 1 || saved.Incomplete != 1 || saved.Attempts != 3 || saved.Trials[2].Error == "" {
		t.Fatalf("incorrect totals: %+v", saved)
	}
	s := saved.Summary[0]
	if s.FaultToMotionStop.Samples != 1 || s.AllComplete.FaultToMotionStop.Samples != 2 || s.AllComplete.FaultToMotionStop.MaxNS != 2000000 {
		t.Fatal("slow failed observation missing from complete trace distribution")
	}
	page, err := os.ReadFile(filepath.Join(dir, "acceptance.html"))
	if err != nil || strings.Contains(string(page), "<script>") || !strings.Contains(string(page), "2 · 1.000 / 2.000 / 2.000") || !strings.Contains(string(page), "connection failed &lt;script&gt;") {
		t.Fatalf("invalid HTML report: %v", err)
	}
}
