package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"regexp"

	"faultline/internal/evidence"
	"faultline/internal/runner"
)

type campaign struct {
	Schema int              `json:"schema"`
	Cases  []acceptanceCase `json:"cases"`
	Order  string           `json:"order,omitempty"`
}

type campaignReport struct {
	Campaign        campaign        `json:"campaign"`
	RequestedPairs  int             `json:"requested_pairs,omitempty"`
	ProbeTranscript string          `json:"probe_transcript,omitempty"`
	Revision        string          `json:"revision"`
	VM              evidence.Target `json:"vm"`
	Planned         int             `json:"planned"`
	Attempts        int             `json:"attempts"`
	Passed          int             `json:"passed_runs"`
	Failed          int             `json:"failed_runs"`
	Incomplete      int             `json:"incomplete_runs"`
	Trials          []trial         `json:"trials"`
	Summary         []cohort        `json:"summary"`
}

func readCampaign(path string) (campaign, error) {
	var plan campaign
	file, err := os.Open(path)
	if err != nil {
		return plan, err
	}
	defer file.Close()
	const limit = 64 * 1024
	data, err := io.ReadAll(io.LimitReader(file, limit+1))
	if err != nil {
		return plan, err
	}
	if len(data) > limit {
		return plan, errors.New("campaign exceeds 64 KiB")
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&plan); err != nil {
		return plan, fmt.Errorf("read campaign: %w", err)
	}
	if _, err := decoder.Token(); err != io.EOF {
		return plan, errors.New("expected a single campaign object")
	}
	return plan, nil
}

func (p campaign) validate() error {
	if p.Schema != 1 || len(p.Cases) == 0 || len(p.Cases) > 16 {
		return errors.New("expected campaign schema 1 and 1–16 cases")
	}
	names := make(map[string]bool)
	validName := regexp.MustCompile("^[a-zA-Z0-9][a-zA-Z0-9_-]{0,47}$")
	attempts := 0
	for _, c := range p.Cases {
		if !validName.MatchString(c.Name) || names[c.Name] {
			return fmt.Errorf("invalid or repeated case name %q", c.Name)
		}
		names[c.Name] = true
		if c.Repetitions < 1 || c.Repetitions > 20 {
			return fmt.Errorf("%s: repetitions must be 1–20", c.Name)
		}
		attempts += c.Repetitions
		if err := c.Config.Validate(c.Scenario, c.Profile); err != nil {
			return fmt.Errorf("%s: %w", c.Name, err)
		}
	}
	if attempts > 100 {
		return errors.New("campaign exceeds 100 attempts")
	}
	switch p.Order {
	case "", "round-robin":
	case "standard":
		if len(p.Cases) < 4 || !reflect.DeepEqual(p, defaultCampaign(p.Cases[1].Repetitions, len(p.Cases) > 4)) {
			return errors.New("standard order is reserved for the built-in acceptance cases")
		}
	default:
		return errors.New("custom campaigns use round-robin order")
	}
	return nil
}

type scheduledTrial struct {
	Case         acceptanceCase
	Iteration    int
	RequiresCore bool
}

func (p campaign) schedule() []scheduledTrial {
	var schedule []scheduledTrial
	rounds := p.Cases
	if p.Order == "standard" {
		schedule = append(schedule, scheduledTrial{p.Cases[0], 1, false})
		rounds = p.Cases[1:3]
	}
	for i := 1; i <= 20; i++ {
		for _, c := range rounds {
			if i <= c.Repetitions {
				schedule = append(schedule, scheduledTrial{c, i, false})
			}
		}
	}
	if p.Order == "standard" {
		schedule = append(schedule, scheduledTrial{p.Cases[3], 1, false})
		for _, c := range p.Cases[4:] {
			schedule = append(schedule, scheduledTrial{c, 1, true})
		}
	}
	return schedule
}

type runExperiment func(context.Context, runner.Connection, runner.Options) (runner.Result, error)

func (r *campaignReport) execute(ctx context.Context, conn runner.Connection, opts runner.Options, run runExperiment) error {
	steps := r.Campaign.schedule()
	r.Planned = len(steps)
	var failures []error
	coreFailed := false
	var identity *evidence.Target
	for _, step := range steps {
		if ctx.Err() != nil || step.RequiresCore && coreFailed {
			break
		}
		c := step.Case
		opts.Scenario, opts.Profile, opts.Config = c.Scenario, c.Profile, c.Config
		id, err := runner.NewRunID()
		if err != nil {
			return err
		}
		opts.RunID = id
		// Reserve an attempt before SSH. A killed collector leaves an incomplete record.
		r.Trials = append(r.Trials, trial{Case: c, Iteration: step.Iteration, Run: id, Error: "attempt started without a final report"})
		if err := r.save(opts.Directory); err != nil {
			return err
		}
		t := &r.Trials[len(r.Trials)-1]
		result, err := run(ctx, conn, opts)
		transportFailed := err != nil
		if result.Directory == "" {
			t.Run = ""
		}
		if result.Report.Manifest.RunID != "" {
			target := result.Report.Manifest.Target
			t.Target = &target
			if identity == nil {
				identity = t.Target
			}
			if *identity != target {
				err = errors.Join(err, errors.New("target identity changed during campaign"))
				transportFailed = true
			}
		}
		if err == nil {
			t.Complete, t.Assertions = result.Report.Complete, result.Report.Assertions
			t.Metrics = &result.Report.Metrics
			err = runner.Failure(result.Report)
		}
		t.Error = ""
		if err != nil {
			t.Error = err.Error()
			failures = append(failures, fmt.Errorf("%s trial %d: %w", c.Name, step.Iteration, err))
			if !step.RequiresCore {
				coreFailed = true
			}
		}
		if err := r.save(opts.Directory); err != nil {
			return errors.Join(err, errors.Join(failures...))
		}
		if transportFailed {
			break
		}
	}
	if len(r.Trials) == 0 {
		if err := r.save(opts.Directory); err != nil {
			return err
		}
	}
	return errors.Join(append(failures, ctx.Err())...)
}

func (r *campaignReport) save(dir string) error {
	r.Attempts = len(r.Trials)
	r.Passed, r.Failed, r.Incomplete = 0, 0, 0
	r.Summary = nil
	for _, c := range r.Campaign.Cases {
		s := summarize(c, r.Trials)
		r.Summary = append(r.Summary, s)
		r.Passed += s.Passed
		r.Failed += s.Failed
		r.Incomplete += s.Incomplete
	}
	if err := runner.WriteJSON(filepath.Join(dir, "acceptance.json"), r); err != nil {
		return err
	}
	return r.writeHTML(dir)
}
