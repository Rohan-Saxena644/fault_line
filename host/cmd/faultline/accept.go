package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"reflect"

	"faultline/internal/evidence"
	"faultline/internal/runner"
)

type acceptanceCase struct {
	Name        string          `json:"name"`
	Scenario    string          `json:"scenario"`
	Profile     string          `json:"profile"`
	Config      evidence.Config `json:"config"`
	Repetitions int             `json:"repetitions"`
}

type trial struct {
	Case       acceptanceCase       `json:"case"`
	Iteration  int                  `json:"iteration"`
	Target     *evidence.Target     `json:"target,omitempty"`
	Run        string               `json:"run,omitempty"`
	Complete   bool                 `json:"complete"`
	Assertions []evidence.Assertion `json:"assertions,omitempty"`
	Metrics    *evidence.Metrics    `json:"metrics"`
	Error      string               `json:"error,omitempty"`
}

type cohort struct {
	Case       acceptanceCase `json:"case"`
	Attempts   int            `json:"attempts"`
	Complete   int            `json:"complete_runs"`
	Passed     int            `json:"passed_runs"`
	Failed     int            `json:"failed_runs"`
	Incomplete int            `json:"incomplete_runs"`
	measurements
	AllComplete measurements `json:"all_complete"`
}

type measurements struct {
	Deadlines         *evidence.Deadlines `json:"deadlines"`
	FaultToDetect     *evidence.Latency   `json:"fault_to_detection"`
	DetectionToStop   *evidence.Latency   `json:"detection_to_stop"`
	FaultToStop       *evidence.Latency   `json:"fault_to_stop"`
	FaultToMotionStop *evidence.Latency   `json:"fault_to_motion_stop"`
	WatchdogOverrun   *evidence.Latency   `json:"watchdog_overrun"`
	Recovery          *evidence.Latency   `json:"recovery"`
}

func summarize(c acceptanceCase, trials []trial) cohort {
	summary := cohort{Case: c}
	var passed, complete []*evidence.Metrics
	for _, t := range trials {
		if !reflect.DeepEqual(t.Case, c) {
			continue
		}
		summary.Attempts++
		if !t.Complete {
			summary.Incomplete++
			continue
		}
		summary.Complete++
		if t.Metrics != nil {
			complete = append(complete, t.Metrics)
		}
		if t.Error != "" || t.Metrics == nil {
			summary.Failed++
			continue
		}
		summary.Passed++
		passed = append(passed, t.Metrics)
	}
	summary.measurements = aggregate(passed)
	summary.AllComplete = aggregate(complete)
	return summary
}

func aggregate(records []*evidence.Metrics) measurements {
	var summary measurements
	var detection, afterDetection, total, motion, watchdog, recovery []uint64
	for _, m := range records {
		if m.Deadlines != nil {
			if summary.Deadlines == nil {
				summary.Deadlines = new(evidence.Deadlines)
			}
			summary.Deadlines.Observed += m.Deadlines.Observed
			summary.Deadlines.Misses += m.Deadlines.Misses
			summary.Deadlines.Unknown += m.Deadlines.Unknown
		}
		if m.FaultToDetection != nil {
			detection = append(detection, *m.FaultToDetection)
		}
		if m.DetectionToStop != nil {
			afterDetection = append(afterDetection, *m.DetectionToStop)
		}
		if m.FaultToStop != nil {
			total = append(total, *m.FaultToStop)
		}
		if m.FaultToMotionStop != nil {
			motion = append(motion, *m.FaultToMotionStop)
		}
		if m.WatchdogOverrun != nil {
			watchdog = append(watchdog, *m.WatchdogOverrun)
		}
		if m.Recovery != nil {
			recovery = append(recovery, *m.Recovery)
		}
	}
	summary.FaultToDetect = evidence.SummarizeLatencies(detection)
	summary.DetectionToStop = evidence.SummarizeLatencies(afterDetection)
	summary.FaultToStop = evidence.SummarizeLatencies(total)
	summary.FaultToMotionStop = evidence.SummarizeLatencies(motion)
	summary.WatchdogOverrun = evidence.SummarizeLatencies(watchdog)
	summary.Recovery = evidence.SummarizeLatencies(recovery)
	return summary
}

func accept(ctx context.Context, args []string) error {
	var options runner.Options
	flags := flag.NewFlagSet("accept", flag.ContinueOnError)
	conn := runFlags(flags, &options)
	repeat := flags.Int("repeat", 1, "number of matched baseline and protected trials (1–20)")
	probeTranscript := flags.String("probe-transcript", "", "native IPC probe transcript to save beside the acceptance report")
	phaseB := flags.Bool("phase-b", false, "also run watchdog, delayed receive, sensor restart, stale reading, and controller termination")
	campaignPath := flags.String("campaign", "", "JSON campaign file in place of the default suite")
	planOnly := flags.Bool("plan", false, "validate and print the campaign without contacting the target")
	if err := parseFlags(flags, args); err != nil {
		return err
	}
	if *repeat < 1 || *repeat > 20 {
		return errors.New("repeat must be between 1 and 20")
	}
	var plan campaign
	if *campaignPath != "" {
		if *phaseB || *repeat != 1 {
			return errors.New("set repetitions and cases in the campaign file instead of -repeat or -phase-b")
		}
		var err error
		plan, err = readCampaign(*campaignPath)
		if err != nil {
			return err
		}
	} else {
		plan = defaultCampaign(*repeat, *phaseB)
	}
	if err := plan.validate(); err != nil {
		return err
	}
	if *planOnly {
		return printJSON(plan)
	}
	if conn.Destination == "" {
		return errors.New("provide -ssh for native acceptance")
	}
	if options.VM.VCPUs < 0 || options.VM.MemoryMiB < 0 {
		return errors.New("VM settings cannot be negative")
	}
	if options.Revision == "" {
		options.Revision = collectRevision(ctx)
	}
	if err := os.MkdirAll(options.Directory, 0700); err != nil {
		return err
	}
	dir, err := os.MkdirTemp(options.Directory, "acceptance-")
	if err != nil {
		return err
	}
	options.Directory = dir
	report := campaignReport{Campaign: plan, Revision: options.Revision, VM: options.VM}
	if *campaignPath == "" {
		report.RequestedPairs = *repeat
	}
	if *probeTranscript != "" {
		const name = "ipc-probe.txt"
		if err := copyProbeTranscript(*probeTranscript, filepath.Join(dir, name)); err != nil {
			return fmt.Errorf("save IPC probe transcript: %w", err)
		}
		report.ProbeTranscript = name
	}
	fmt.Println(filepath.Join(dir, "acceptance.json"))
	return report.execute(ctx, *conn, options, runner.Run)
}

func defaultCampaign(repeat int, phaseB bool) campaign {
	cases := []acceptanceCase{
		{Name: "healthy", Scenario: "healthy", Profile: "protected", Config: runner.Defaults("healthy", "protected")},
		{Name: "baseline-delay", Scenario: "delayed-reply", Profile: "baseline", Config: runner.Defaults("delayed-reply", "baseline")},
		{Name: "protected-delay", Scenario: "delayed-reply", Profile: "protected", Config: runner.Defaults("delayed-reply", "protected")},
		{Name: "protected-rearm", Scenario: "delayed-reply", Profile: "protected", Config: runner.Defaults("delayed-reply", "protected")},
	}
	cases[3].Config.RunLimitMS = 5000
	cases[3].Config.RearmCheck = true
	if phaseB {
		for _, c := range []struct {
			name, scenario, profile string
			rearm                   bool
			timeoutMS               uint32
		}{
			{"watchdog-healthy", "healthy", "watchdog", false, 0},
			{"watchdog-delay", "delayed-reply", "watchdog", false, 0},
			{"watchdog-blocked-controller", "delayed-reply", "watchdog", false, 800},
			{"protected-delayed-receive", "delayed-receive", "protected", false, 0},
			{"protected-sensor-restart", "sensor-termination", "protected", true, 0},
			{"watchdog-stale-reading", "stale-reading", "watchdog", true, 0},
			{"watchdog-controller-termination", "controller-termination", "watchdog", false, 0},
		} {
			config := runner.Defaults(c.scenario, c.profile)
			config.RearmCheck = c.rearm
			if c.timeoutMS != 0 {
				config.SensorTimeoutMS = c.timeoutMS
			}
			cases = append(cases, acceptanceCase{Name: c.name, Scenario: c.scenario, Profile: c.profile, Config: config})
		}
	}
	for i := range cases {
		cases[i].Repetitions = 1
	}
	cases[1].Repetitions, cases[2].Repetitions = repeat, repeat
	return campaign{Schema: 1, Cases: cases, Order: "standard"}
}

func copyProbeTranscript(source, destination string) error {
	const limit = 256 * 1024
	info, err := os.Stat(source)
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return errors.New("expected a regular transcript file")
	}
	file, err := os.Open(source)
	if err != nil {
		return err
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, limit+1))
	if err != nil {
		return err
	}
	if len(data) == 0 || len(data) > limit {
		return errors.New("transcript must contain between 1 byte and 256 KiB")
	}
	return os.WriteFile(destination, data, 0600)
}
