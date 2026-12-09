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
	DeadlineMS      uint32 `json:"deadline_ms"`
	RunLimitMS      uint32 `json:"run_limit_ms"`
	SensorDelayMS   uint32 `json:"sensor_delay_ms"`
	SensorTimeoutMS uint32 `json:"sensor_timeout_ms"`
	RearmCheck      bool   `json:"rearm_check,omitempty"`
}

const RearmHoldNS = 400 * nsPerMS

type Manifest struct {
	Schema   int    `json:"schema"`
	RunID    string `json:"run_id"`
	Source   string `json:"source"`
	Scenario string `json:"scenario"`
	Profile  string `json:"profile"`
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
	if config.DeadlineMS == 0 || config.RunLimitMS <= config.DeadlineMS || config.RunLimitMS > 60000 {
		return errors.New("run limit must exceed the deadline and be at most 60000 ms")
	}
	switch profile {
	case "baseline":
		if config.SensorTimeoutMS != 0 {
			return errors.New("baseline profile must disable the sensor timeout")
		}
	case "protected":
		if config.SensorTimeoutMS == 0 || config.SensorTimeoutMS >= config.RunLimitMS {
			return errors.New("protected profile sensor timeout must be positive and shorter than the run limit")
		}
	default:
		return errors.New("profile must be baseline or protected")
	}
	switch scenario {
	case "healthy":
		if config.SensorDelayMS != 0 {
			return errors.New("healthy scenario must leave the sensor delay disabled")
		}
	case "delayed-reply":
		if config.SensorDelayMS <= config.DeadlineMS || config.SensorDelayMS > 60000 {
			return errors.New("sensor delay must exceed the deadline and be at most 60000 ms")
		}
	default:
		return errors.New("scenario must be healthy or delayed-reply")
	}
	if config.RearmCheck && (scenario != "delayed-reply" || profile != "protected" ||
		config.RunLimitMS < config.SensorDelayMS+RearmHoldNS/nsPerMS+1000) {
		return errors.New("rearm check requires a protected delayed-reply run with time for recovery and a stopped hold")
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
	case "rearm_accepted":
		process, request = "supervisor", true
	case "process_started", "process_ready", "process_exited":
		if e.Process != "sensor" && e.Process != "controller" && e.Process != "actuator" {
			return errors.New("process lifecycle event must identify a conveyor process")
		}
		process = e.Process
	case "sensor_request", "sensor_reply", "request_timeout", "sensor_unavailable", "stale_rejected", "stop_request", "ready_to_rearm", "rearmed":
		process, request = "controller", true
	case "request_received", "fault_applied", "late_reply":
		process, request = "sensor", true
	case "actuator_stop_ack":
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
	if e.PositionMM != nil && (*e.PositionMM >= 2000 || (e.Kind != "actuator_state" && e.Kind != "sensor_reply")) {
		return errors.New("invalid belt position field")
	}
	if e.Kind == "actuator_state" && e.PositionMM == nil {
		return errors.New("actuator state must carry a belt position")
	}
	if (e.ReadingSeq != 0 || e.ReadingGen != 0) &&
		(e.Kind != "sensor_reply" || e.ReadingSeq == 0 || e.ReadingGen == 0 || e.PositionMM == nil) {
		return errors.New("invalid sensor reading identity")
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
