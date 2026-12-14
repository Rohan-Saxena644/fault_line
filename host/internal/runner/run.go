package runner

import (
	"bufio"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"faultline/internal/evidence"
)

type Options struct {
	RunID     string
	Directory string
	Scenario  string
	Profile   string
	Config    evidence.Config
	Revision  string
	VM        evidence.Target
	Commands  <-chan string
	Manual    bool
}

func Defaults(scenario, profile string) evidence.Config {
	config := evidence.Config{DeadlineMS: 80, RunLimitMS: 1500}
	switch scenario {
	case "delayed-reply":
		config.SensorDelayMS = 2000
	case "delayed-receive":
		config.SensorDelayMS = 700
	case "sensor-termination", "stale-reading", "controller-termination":
		config.RunLimitMS = 2200
	}
	if profile == "protected" || profile == "watchdog" {
		config.SensorTimeoutMS = 80
	}
	if profile == "watchdog" {
		config.LeaseMS = 350
	}
	return config
}

func (o Options) Validate() error {
	if o.Manual && o.Scenario != "healthy" && o.Scenario != "delayed-reply" {
		return errors.New("manual injection supports healthy and delayed-reply runs")
	}
	return o.Config.Validate(o.Scenario, o.Profile)
}

type Result struct {
	Directory string
	Report    evidence.Report
}

func NewRunID() (string, error) {
	var token [16]byte
	if _, err := rand.Read(token[:]); err != nil {
		return "", err
	}
	return hex.EncodeToString(token[:]), nil
}

func Run(ctx context.Context, conn Connection, options Options) (Result, error) {
	var result Result
	if err := options.Validate(); err != nil {
		return result, err
	}
	target, err := conn.Check(ctx)
	if err != nil {
		return result, err
	}
	target.ImageBuild, target.QEMUVersion = options.VM.ImageBuild, options.VM.QEMUVersion
	target.Accelerator, target.VCPUs, target.MemoryMiB = options.VM.Accelerator, options.VM.VCPUs, options.VM.MemoryMiB
	if options.RunID == "" {
		options.RunID, err = NewRunID()
		if err != nil {
			return result, err
		}
	}
	manifest := evidence.Manifest{
		Schema: 1, Source: "qnx", RunID: options.RunID, Scenario: options.Scenario,
		Profile: options.Profile, Manual: options.Manual, Revision: options.Revision, Target: target, Config: options.Config,
	}
	if err := manifest.Validate(); err != nil {
		return result, err
	}
	if err := os.MkdirAll(options.Directory, 0700); err != nil {
		return result, err
	}
	result.Directory = filepath.Join(options.Directory, manifest.RunID)
	if err := os.Mkdir(result.Directory, 0700); err != nil {
		return Result{}, err
	}
	if err := WriteJSON(filepath.Join(result.Directory, "manifest.json"), manifest); err != nil {
		return result, err
	}
	issues := capture(ctx, conn, options, manifest, result.Directory)
	trace, err := os.Open(filepath.Join(result.Directory, "events.ndjson"))
	var events []evidence.Event
	if err == nil {
		events, err = evidence.ReadEvents(trace, manifest.RunID)
		_ = trace.Close()
	}
	if err != nil {
		issues = append(issues, err.Error())
	}
	result.Report = evidence.Analyze(manifest, events, issues...)
	if err := WriteJSON(filepath.Join(result.Directory, "report.json"), result.Report); err != nil {
		return result, err
	}
	return result, nil
}

func WriteJSON(path string, value any) error {
	data, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return err
	}
	file, err := os.CreateTemp(filepath.Dir(path), ".faultline-json-*")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	_, writeErr := file.Write(append(data, '\n'))
	if err := errors.Join(writeErr, file.Close()); err != nil {
		return err
	}
	return os.Rename(file.Name(), path)
}

func capture(ctx context.Context, conn Connection, options Options, manifest evidence.Manifest, dir string) []string {
	budget := time.Duration(manifest.Config.RunLimitMS) * time.Millisecond
	// Keep the SSH session open long enough for target-owned cleanup on Ctrl+C.
	remoteCtx, cancel := context.WithTimeout(context.Background(), budget+8*time.Second)
	defer cancel()
	mode := "auto"
	if options.Manual {
		mode = "manual"
	}
	args := []string{"run", manifest.RunID,
		strconv.Itoa(int(manifest.Config.SensorTimeoutMS)), strconv.Itoa(int(manifest.Config.SensorDelayMS)),
		strconv.Itoa(int(manifest.Config.RunLimitMS)), mode}
	if manifest.Config.LeaseMS != 0 || (manifest.Scenario != "healthy" && manifest.Scenario != "delayed-reply") {
		args = append(args, manifest.Scenario, strconv.Itoa(int(manifest.Config.LeaseMS)))
	}
	cmd, err := conn.command(remoteCtx, args...)
	if err != nil {
		return []string{err.Error()}
	}
	var stderr cappedLog
	cmd.Stderr = &stderr
	out, err := cmd.StdoutPipe()
	if err != nil {
		return []string{err.Error()}
	}
	in, err := cmd.StdinPipe()
	if err != nil {
		_ = out.Close()
		return []string{err.Error()}
	}
	defer in.Close()
	defer out.Close()
	if err := cmd.Start(); err != nil {
		return []string{err.Error()}
	}
	finished := make(chan struct{})
	defer close(finished)
	go forwardCommands(ctx, cancel, finished, in, options.Commands)
	var observe func([]byte) error
	if manifest.Config.RearmCheck {
		var check rearmCheck
		observe = func(record []byte) error {
			event, err := evidence.DecodeEvent(record, manifest.RunID)
			if err == nil && check.shouldRearm(event) {
				_, err := io.WriteString(in, "rearm\n")
				return err
			}
			return nil
		}
	}
	var issues []string
	if err := receiveFiles(out, dir, observe); err != nil {
		issues = append(issues, fmt.Sprintf("event capture: %s", err))
		_, _ = io.WriteString(in, "stop\n")
		_ = out.Close()
	}
	if err := cmd.Wait(); err != nil {
		issues = append(issues, fmt.Sprintf("target session: %s", err))
	}
	if stderr.data.Len() != 0 || stderr.truncated {
		diagnostic := stderr.data.String()
		if stderr.truncated {
			diagnostic += "\n[diagnostics truncated]\n"
		}
		if err := os.WriteFile(filepath.Join(dir, "target.stderr.log"), []byte(diagnostic), 0600); err != nil {
			issues = append(issues, err.Error())
		}
	}
	return issues
}

func forwardCommands(ctx context.Context, cancel context.CancelFunc, finished <-chan struct{}, in io.Writer, commands <-chan string) {
	for {
		select {
		case <-finished:
			return
		case <-ctx.Done():
			_, _ = io.WriteString(in, "stop\n")
			timer := time.NewTimer(1500 * time.Millisecond)
			defer timer.Stop()
			select {
			case <-finished:
			case <-timer.C:
				cancel()
			}
			return
		case command, ok := <-commands:
			if !ok {
				commands = nil
				continue
			}
			switch command {
			case "delay", "rearm", "stop":
				if _, err := io.WriteString(in, command+"\n"); err != nil {
					return
				}
			}
		}
	}
}

func receiveFiles(out io.Reader, dir string, observe func([]byte) error) (err error) {
	raw, err := os.OpenFile(filepath.Join(dir, "events.ndjson"), os.O_CREATE|os.O_WRONLY|os.O_EXCL, 0600)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, raw.Close()) }()
	receipts, err := os.OpenFile(filepath.Join(dir, "receipts.ndjson"), os.O_CREATE|os.O_WRONLY|os.O_EXCL, 0600)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, receipts.Close()) }()

	reader := bufio.NewReaderSize(out, 4096)
	for line := 1; ; line++ {
		data, readErr := reader.ReadSlice('\n')
		if errors.Is(readErr, io.EOF) && len(data) == 0 {
			return nil
		}
		received := time.Now().UTC()
		if line > 10000 {
			return errors.New("event count exceeds 10000")
		}
		if _, err := raw.Write(data); err != nil {
			return err
		}
		if _, err := fmt.Fprintf(receipts, "{\"line\":%d,\"received_at\":%q}\n", line, received.Format(time.RFC3339Nano)); err != nil {
			return err
		}
		if readErr != nil {
			return fmt.Errorf("invalid event record %d: %w", line, readErr)
		}
		if observe != nil {
			if err := observe(data); err != nil {
				return fmt.Errorf("send rearm command: %w", err)
			}
		}
	}
}

func Failure(report evidence.Report) error {
	if !report.Complete {
		return fmt.Errorf("incomplete trace (%s)", strings.Join(report.Issues, ", "))
	}
	for _, assertion := range report.Assertions {
		if assertion.Result != "pass" {
			return fmt.Errorf("%s assertion: %s", assertion.Name, assertion.Result)
		}
	}
	return nil
}
