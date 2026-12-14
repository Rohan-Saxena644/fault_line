package evidence

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
)

const (
	maxManifestBytes = 16 * 1024
	maxEventBytes    = 4096
	maxEvents        = 10000
)

type Target struct {
	OS          string `json:"os"`
	Release     string `json:"release"`
	Arch        string `json:"arch"`
	ImageBuild  string `json:"image_build,omitempty"`
	QEMUVersion string `json:"qemu_version,omitempty"`
	Accelerator string `json:"accelerator,omitempty"`
	VCPUs       int    `json:"vcpus,omitempty"`
	MemoryMiB   int    `json:"memory_mib,omitempty"`
}

type Config struct {
	DeadlineMS      uint32  `json:"deadline_ms"`
	RunLimitMS      uint32  `json:"run_limit_ms"`
	SensorDelayMS   uint32  `json:"sensor_delay_ms"`
	SensorTimeoutMS uint32  `json:"sensor_timeout_ms"`
	LeaseMS         uint32  `json:"lease_ms,omitempty"`
	RearmCheck      bool    `json:"rearm_check,omitempty"`
	Assertions      *Limits `json:"assertions,omitempty"`
}

const RearmHoldNS = 400 * nsPerMS

type Manifest struct {
	Schema   int    `json:"schema"`
	RunID    string `json:"run_id"`
	Source   string `json:"source"`
	Scenario string `json:"scenario"`
	Profile  string `json:"profile"`
	Manual   bool   `json:"manual,omitempty"`
	Revision string `json:"revision,omitempty"`
	Target   Target `json:"target"`
	Config   Config `json:"config"`
}

type Event struct {
	RunID         string  `json:"run_id"`
	Sequence      uint32  `json:"seq"`
	MonotonicNS   uint64  `json:"mono_ns"`
	Process       string  `json:"process"`
	PID           int32   `json:"pid"`
	Generation    uint32  `json:"generation"`
	Kind          string  `json:"kind"`
	Request       uint32  `json:"request_id,omitempty"`
	DroppedEvents *uint32 `json:"dropped_events,omitempty"`
	Reason        string  `json:"reason,omitempty"`
	State         string  `json:"state,omitempty"`
	Moving        *bool   `json:"moving,omitempty"`
	PositionMM    *uint32 `json:"position_mm,omitempty"`
	ReadingSeq    uint32  `json:"reading_seq,omitempty"`
	ReadingGen    uint32  `json:"reading_generation,omitempty"`
	LeaseDeadline uint64  `json:"lease_deadline_ns,omitempty"`
	SampledAt     uint64  `json:"sampled_at_ns,omitempty"`
	TargetPID     int32   `json:"target_pid,omitempty"`
	Signal        uint32  `json:"signal,omitempty"`
	IPCError      string  `json:"ipc_error,omitempty"`
}

func decode(data []byte, destination any) error {
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(destination); err != nil {
		return err
	}
	if err := decoder.Decode(new(json.RawMessage)); err != io.EOF {
		return errors.New("expected exactly one JSON value")
	}
	return nil
}

func ReadManifest(reader io.Reader) (Manifest, error) {
	var manifest Manifest
	data, err := io.ReadAll(io.LimitReader(reader, maxManifestBytes+1))
	if err != nil {
		return manifest, err
	}
	if len(data) > maxManifestBytes {
		return manifest, errors.New("manifest exceeds 16 KiB")
	}
	if err := decode(data, &manifest); err != nil {
		return manifest, err
	}
	return manifest, manifest.Validate()
}

func validID(id string) bool {
	if len(id) == 0 || len(id) > 64 {
		return false
	}
	for _, ch := range id {
		if !strings.ContainsRune("0123456789abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ-_", ch) {
			return false
		}
	}
	return true
}

func (m Manifest) Validate() error {
	if m.Schema != 1 || !validID(m.RunID) {
		return errors.New("expected schema 1 and a valid run ID")
	}
	switch m.Source {
	case "qnx":
		target := m.Target
		if target.OS != "QNX" || (target.Release != "8.0" && !strings.HasPrefix(target.Release, "8.0.")) || target.Arch != "x86_64" {
			return errors.New("QNX evidence must identify a QNX 8.0 x86_64 target")
		}
	case "fixture":
	default:
		return errors.New("source must be qnx or fixture")
	}
	return m.Config.Validate(m.Scenario, m.Profile)
}

func (config Config) Validate(scenario, profile string) error {
	if config.Assertions != nil {
		if err := config.Assertions.validate(scenario, profile); err != nil {
			return err
		}
	}
	if config.DeadlineMS == 0 || config.RunLimitMS <= config.DeadlineMS || config.RunLimitMS > 60000 {
		return errors.New("run limit must exceed the deadline and be at most 60000 ms")
	}
	switch profile {
	case "baseline":
		if config.SensorTimeoutMS != 0 {
			return errors.New("baseline profile must disable the sensor timeout")
		}
	case "protected", "watchdog":
		if config.SensorTimeoutMS == 0 || config.SensorTimeoutMS >= config.RunLimitMS {
			return errors.New("protected profile sensor timeout must be positive and shorter than the run limit")
		}
	default:
		return errors.New("profile must be baseline, protected, or watchdog")
	}
	if profile == "watchdog" {
		if config.LeaseMS < 200 || config.LeaseMS > 5000 || config.LeaseMS >= config.RunLimitMS {
			return errors.New("watchdog lease must be between 200 and 5000 ms and shorter than the run limit")
		}
	} else if config.LeaseMS != 0 {
		return errors.New("only the watchdog profile can enable a lease")
	}
	switch scenario {
	case "healthy", "sensor-termination", "stale-reading", "controller-termination":
		if config.SensorDelayMS != 0 {
			return errors.New("this scenario must leave the sensor delay disabled")
		}
	case "delayed-reply", "delayed-receive":
		if config.SensorDelayMS <= config.DeadlineMS || config.SensorDelayMS > 60000 {
			return errors.New("sensor delay must exceed the deadline and be at most 60000 ms")
		}
	default:
		return errors.New("unknown fault scenario")
	}
	if scenario == "controller-termination" && profile != "watchdog" {
		return errors.New("controller termination requires the watchdog profile")
	}
	if profile == "baseline" && scenario != "healthy" && scenario != "delayed-reply" {
		return errors.New("baseline supports healthy and delayed-reply runs")
	}
	if config.RearmCheck {
		switch scenario {
		case "delayed-reply", "sensor-termination", "stale-reading":
			if profile != "baseline" && config.RunLimitMS >= config.SensorDelayMS+RearmHoldNS/nsPerMS+1000 {
				return nil
			}
		}
		return errors.New("rearm check requires a recoverable protected fault with time for a stopped hold")
	}
	return nil
}

func (e Event) validate(runID string) error {
	if e.RunID != runID || e.Sequence == 0 || e.MonotonicNS == 0 || e.PID <= 0 || e.Generation == 0 {
		return errors.New("event is missing run, sequence, timestamp, or process identity")
	}
	var process string
	var request bool
	switch e.Kind {
	case "run_started", "run_ended", "cleanup_started", "fault_armed", "rearm_rejected":
		process = "supervisor"
	case "rearm_accepted", "sensor_terminated", "controller_terminated":
		process, request = "supervisor", true
	case "process_started", "process_ready", "process_exited":
		if e.Process != "sensor" && e.Process != "controller" && e.Process != "actuator" {
			return errors.New("process lifecycle event must identify a conveyor process")
		}
		process = e.Process
	case "sensor_request", "sensor_reply", "request_timeout", "sensor_unavailable", "stale_rejected", "stop_request", "ready_to_rearm", "rearmed", "sensor_connected":
		process, request = "controller", true
	case "request_received", "fault_applied", "late_reply", "receive_paused", "receive_resumed", "stale_sent":
		process, request = "sensor", true
	case "actuator_stop_ack", "actuator_stopped", "lease_granted", "lease_rejected", "watchdog_expired":
		process, request = "actuator", true
	case "controller_state":
		process = "controller"
	case "actuator_state":
		process = "actuator"
	default:
		return fmt.Errorf("unsupported event kind %q", e.Kind)
	}
	if e.Process != process || (e.Kind != "rearm_rejected" && request != (e.Request > 0)) ||
		(e.DroppedEvents != nil) != (e.Kind == "run_ended") {
		return errors.New("event has invalid process, request ID, or drop counter")
	}
	if e.Kind == "cleanup_started" {
		switch e.Reason {
		case "completed", "harness_timeout", "user_stop", "agent_error":
		default:
			return errors.New("unknown cleanup reason")
		}
	} else if e.Reason != "" {
		return errors.New("cleanup reason is only valid for cleanup_started")
	}
	if e.Kind == "controller_state" {
		switch e.State {
		case "starting", "running", "faulted", "stopped", "recovering", "ready-to-rearm":
		default:
			return errors.New("unknown controller state")
		}
	} else if e.State != "" {
		return errors.New("state is only valid for controller_state")
	}
	if (e.Kind == "actuator_state") != (e.Moving != nil) {
		return errors.New("actuator state must carry a motion flag")
	}
	reading := e.Kind == "sensor_reply" || e.Kind == "stale_rejected" || e.Kind == "stale_sent"
	if e.PositionMM != nil && (*e.PositionMM >= 2000 || (e.Kind != "actuator_state" && !reading)) {
		return errors.New("invalid belt position field")
	}
	if e.Kind == "actuator_state" && e.PositionMM == nil {
		return errors.New("actuator state must carry a belt position")
	}
	if e.Kind == "sensor_connected" {
		if e.ReadingGen == 0 || e.ReadingSeq != 0 {
			return errors.New("sensor connection must identify its generation")
		}
	} else if e.Kind == "lease_granted" {
		if e.ReadingSeq == 0 || e.ReadingGen == 0 || e.SampledAt == 0 || e.LeaseDeadline <= e.SampledAt {
			return errors.New("lease grant must identify the reading and its deadline")
		}
	} else if (e.ReadingSeq != 0 || e.ReadingGen != 0 || e.Kind == "stale_sent") &&
		(!reading || e.ReadingSeq == 0 || e.ReadingGen == 0 || e.PositionMM == nil) {
		return errors.New("invalid sensor reading identity")
	}
	if (e.Kind == "stale_sent" && e.SampledAt == 0) || (e.SampledAt != 0 &&
		((!reading && e.Kind != "lease_granted") || e.SampledAt > e.MonotonicNS)) {
		return errors.New("invalid reading timestamp")
	}
	if (e.Kind == "lease_granted" || e.Kind == "watchdog_expired") != (e.LeaseDeadline > 0) {
		return errors.New("invalid lease deadline field")
	}
	termination := e.Kind == "sensor_terminated" || e.Kind == "controller_terminated"
	if (termination && (e.TargetPID <= 0 || e.Signal == 0)) ||
		(!termination && (e.TargetPID != 0 || (e.Kind != "process_exited" && e.Signal != 0))) {
		return errors.New("invalid termination fields")
	}
	if e.IPCError != "" && (e.Kind != "sensor_unavailable" ||
		(e.IPCError != "ESRCH" && e.IPCError != "EBADF" && e.IPCError != "other" && e.IPCError != "invalid_reading")) {
		return errors.New("invalid IPC error field")
	}
	return nil
}

func DecodeEvent(data []byte, runID string) (Event, error) {
	var event Event
	if len(data) > maxEventBytes {
		return event, errors.New("event exceeds record limit")
	}
	if err := decode(data, &event); err != nil {
		return event, err
	}
	return event, event.validate(runID)
}

func ReadEvents(reader io.Reader, runID string) ([]Event, error) {
	scanner := bufio.NewScanner(reader)
	scanner.Buffer(make([]byte, maxEventBytes), maxEventBytes)
	var events []Event
	for scanner.Scan() {
		line := len(events) + 1
		if line > maxEvents {
			return events, errors.New("trace exceeds 10000 events")
		}
		event, err := DecodeEvent(scanner.Bytes(), runID)
		if err != nil {
			return events, fmt.Errorf("event %d: %w", line, err)
		}
		if line > 1 && event.Sequence <= events[line-2].Sequence {
			return events, fmt.Errorf("event %d: sequence must increase", line)
		}
		events = append(events, event)
	}
	if err := scanner.Err(); err != nil {
		return events, fmt.Errorf("read trace: %w", err)
	}
	return events, nil
}
