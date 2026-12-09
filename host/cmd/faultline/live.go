package main

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"faultline/internal/evidence"
	"faultline/internal/runner"
)

func connectionFlags(flags *flag.FlagSet) *runner.Connection {
	conn := new(runner.Connection)
	flags.StringVar(&conn.Destination, "ssh", "", "SSH destination or config alias")
	flags.IntVar(&conn.Port, "port", 0, "SSH forward port, or zero to use SSH config")
	flags.StringVar(&conn.Agent, "agent", "/data/home/qnxuser/faultline/faultline-target", "absolute path to the agent in the guest")
	return conn
}

func parseFlags(flags *flag.FlagSet, args []string) error {
	if err := flags.Parse(args); err != nil {
		return err
	}
	if flags.NArg() != 0 {
		return errors.New("unexpected positional arguments")
	}
	return nil
}

func check(ctx context.Context, args []string) error {
	flags := flag.NewFlagSet("check", flag.ContinueOnError)
	conn := connectionFlags(flags)
	if err := parseFlags(flags, args); err != nil {
		return err
	}
	target, err := conn.Check(ctx)
	if err != nil {
		return err
	}
	return printJSON(target)
}

func runFlags(flags *flag.FlagSet, options *runner.Options) *runner.Connection {
	conn := connectionFlags(flags)
	flags.StringVar(&options.Directory, "out", "runs", "root directory for recorded runs")
	flags.StringVar(&options.Revision, "revision", "", "software revision (uses the current Git worktree when omitted)")
	flags.StringVar(&options.VM.ImageBuild, "image", "", "QNX guest image package build")
	flags.StringVar(&options.VM.QEMUVersion, "qemu", "", "QEMU version")
	flags.StringVar(&options.VM.Accelerator, "accelerator", "", "QEMU accelerator, for example kvm or tcg")
	flags.IntVar(&options.VM.VCPUs, "vcpus", 0, "guest vCPU count")
	flags.IntVar(&options.VM.MemoryMiB, "memory-mib", 0, "guest RAM in MiB")
	return conn
}

func collectRevision(ctx context.Context) string {
	output, err := exec.CommandContext(ctx, "git", "rev-parse", "HEAD").Output()
	if err != nil {
		return ""
	}
	revision := strings.TrimSpace(string(output))
	status, err := exec.CommandContext(ctx, "git", "status", "--porcelain").Output()
	if err == nil && len(status) != 0 {
		revision += "+dirty"
	}
	return revision
}

func manualCommands(ctx context.Context) <-chan string {
	commands := make(chan string, 4)
	go func() {
		defer close(commands)
		scanner := bufio.NewScanner(os.Stdin)
		for scanner.Scan() {
			select {
			case commands <- strings.TrimSpace(scanner.Text()):
			case <-ctx.Done():
				return
			}
		}
	}()
	return commands
}

func runLive(ctx context.Context, args []string) error {
	var options runner.Options
	flags := flag.NewFlagSet("run", flag.ContinueOnError)
	conn := runFlags(flags, &options)
	flags.StringVar(&options.Scenario, "scenario", "delayed-reply", "healthy or delayed-reply")
	flags.StringVar(&options.Profile, "profile", "protected", "baseline or protected")
	flags.BoolVar(&options.Manual, "manual", false, "accept delay, rearm, and stop on stdin")
	limit := flags.Uint("limit-ms", 0, "override the target supervisor run limit")
	delay := flags.Uint("delay-ms", 0, "override the sensor fault delay")
	deadline := flags.Uint("deadline-ms", 0, "override the application deadline")
	timeout := flags.Uint("timeout-ms", 0, "override the Protected sensor IPC timeout")
	if err := parseFlags(flags, args); err != nil {
		return err
	}
	if *limit > 60000 || *delay > 60000 || *deadline > 60000 || *timeout > 60000 {
		return errors.New("timing values must be at most 60000 ms")
	}
	options.Config = runner.Defaults(options.Scenario, options.Profile)
	if *limit > 0 {
		options.Config.RunLimitMS = uint32(*limit)
	}
	if *delay > 0 {
		options.Config.SensorDelayMS = uint32(*delay)
	}
	if *deadline > 0 {
		options.Config.DeadlineMS = uint32(*deadline)
	}
	if *timeout > 0 {
		options.Config.SensorTimeoutMS = uint32(*timeout)
	}
	if options.Manual {
		options.Commands = manualCommands(ctx)
		fmt.Fprintln(os.Stderr, "Enter delay, rearm, or stop on stdin.")
	}
	if options.Revision == "" {
		options.Revision = collectRevision(ctx)
	}
	result, err := runner.Run(ctx, *conn, options)
	if result.Directory != "" {
		fmt.Println(result.Directory)
	}
	if err != nil {
		return err
	}
	return runner.Failure(result.Report)
}

type acceptanceCase struct {
	Scenario string           `json:"scenario"`
	Profile  string           `json:"profile"`
	Run      string           `json:"run,omitempty"`
	Report   *evidence.Report `json:"report,omitempty"`
	Error    string           `json:"error,omitempty"`
}

func accept(ctx context.Context, args []string) error {
	var options runner.Options
	flags := flag.NewFlagSet("accept", flag.ContinueOnError)
	conn := runFlags(flags, &options)
	if err := parseFlags(flags, args); err != nil {
		return err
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
	cases := []acceptanceCase{
		{Scenario: "healthy", Profile: "protected"},
		{Scenario: "delayed-reply", Profile: "baseline"},
		{Scenario: "delayed-reply", Profile: "protected"},
	}
	var failures []error
	for i := range cases {
		c := &cases[i]
		options.Scenario, options.Profile = c.Scenario, c.Profile
		options.Config = runner.Defaults(c.Scenario, c.Profile)
		result, err := runner.Run(ctx, *conn, options)
		if result.Directory != "" {
			c.Run = filepath.Base(result.Directory)
		}
		if err == nil {
			c.Report = &result.Report
			err = runner.Failure(result.Report)
		}
		if err != nil {
			c.Error = err.Error()
			failures = append(failures, fmt.Errorf("%s %s: %w", c.Scenario, c.Profile, err))
		}
	}
	path := filepath.Join(dir, "acceptance.json")
	if err := runner.WriteJSON(path, cases); err != nil {
		return err
	}
	fmt.Println(path)
	return errors.Join(failures...)
}
