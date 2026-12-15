package main

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"
	"sort"
	"strconv"
	"strings"

	"faultline/internal/evidence"
)

func replay(args []string) error {
	if len(args) != 1 {
		return errors.New("usage: faultline replay report.json")
	}
	file, err := os.Open(args[0])
	if err != nil {
		return err
	}
	defer file.Close()
	report, err := evidence.ReadReplay(file)
	if err != nil {
		return err
	}
	info, err := os.Stdout.Stat()
	if err != nil {
		return err
	}
	return inspectReport(report, os.Stdin, os.Stdout, info.Mode()&os.ModeCharDevice != 0)
}

type terminal struct {
	io.Writer
	interactive bool
}

func (t terminal) paint(code, value string) string {
	if !t.interactive {
		return value
	}
	return "\033[" + code + "m" + value + "\033[0m"
}

func inspectReport(report evidence.Report, input io.Reader, output io.Writer, interactive bool) error {
	t := terminal{output, interactive}
	events := append([]evidence.Event(nil), report.Events...)
	sort.SliceStable(events, func(i, j int) bool { return events[i].MonotonicNS < events[j].MonotonicNS })
	m := report.Manifest
	source := "SYNTHETIC FIXTURE"
	if m.Source == "qnx" {
		source = "RECORDED QNX"
	}
	cursor := 0
	summary := len(events) == 0 || !interactive
	scanner := bufio.NewScanner(input)
	var message string
	for {
		if interactive {
			fmt.Fprint(t, "\033[2J\033[H")
		}
		fmt.Fprintf(t, "%s   %s   %s  /  %s\n", t.paint("1;94", "FaultLine"), t.paint("1;93", source), m.Scenario, m.Profile)
		integrity := t.paint("92", "Trace complete")
		if !report.Complete {
			integrity = t.paint("1;91", "Trace incomplete")
		}
		fmt.Fprintf(t, "%s   %d events   %d missing   %s\n", integrity, len(events), report.MissingEvents, m.RunID)
		fmt.Fprintln(t, t.paint("90", strings.Repeat("─", 78)))
		if summary {
			t.summary(report)
		} else {
			t.timeline(events, cursor)
		}
		if !interactive {
			return nil
		}
		fmt.Fprintln(t, t.paint("90", strings.Repeat("─", 78)))
		fmt.Fprintln(t, t.paint("37", "Enter  next     p  previous     #  jump by sequence     s  summary     q  quit"))
		fmt.Fprint(t, t.paint("94", "> "), message)
		message = ""
		if !scanner.Scan() {
			return scanner.Err()
		}
		command := strings.TrimSpace(scanner.Text())
		if command == "q" {
			return nil
		}
		if command == "s" || len(events) == 0 {
			summary = true
			continue
		}
		switch command {
		case "":
			if !summary {
				cursor = min(cursor+1, len(events)-1)
			}
		case "p":
			cursor = max(cursor-1, 0)
		default:
			sequence, err := strconv.ParseUint(command, 10, 32)
			found := false
			if err == nil {
				for i, event := range events {
					if event.Sequence == uint32(sequence) {
						cursor, found = i, true
						break
					}
				}
			}
			if !found {
				message = "Sequence unavailable. Try again: "
				continue
			}
		}
		summary = false
	}
}

func eventDetail(e evidence.Event) string {
	switch {
	case e.Kind == "actuator_state":
		state := "STOPPED"
		if *e.Moving {
			state = "MOVING"
		}
		return fmt.Sprintf("%s  %d mm", state, *e.PositionMM)
	case e.ReadingSeq != 0:
		return fmt.Sprintf("reading %d / gen %d", e.ReadingSeq, e.ReadingGen)
	case e.State != "":
		return e.State
	case e.IPCError != "":
		return e.IPCError
	case e.Reason != "":
		return e.Reason
	case e.TargetPID != 0:
		return fmt.Sprintf("PID %d", e.TargetPID)
	case e.DroppedEvents != nil:
		return fmt.Sprintf("%d dropped", *e.DroppedEvents)
	}
	return ""
}

func (t terminal) timeline(events []evidence.Event, cursor int) {
	selected := events[cursor]
	motion := "Awaiting sample"
	for i := cursor; i >= 0; i-- {
		if events[i].Kind == "actuator_state" {
			motion = fmt.Sprintf("%s  (#%d)", eventDetail(events[i]), events[i].Sequence)
			break
		}
	}
	fmt.Fprintf(t, "PID %d / gen %d    Last actuator sample   %s\n\n", selected.PID, selected.Generation, t.paint("1;96", motion))
	fmt.Fprintln(t, t.paint("90", "    ID      T+ ms   Process      Req    Event                   Detail"))
	colors := map[string]string{"sensor": "96", "controller": "95", "actuator": "92", "supervisor": "93"}
	start := max(0, min(cursor-5, len(events)-10))
	for i := start; i < min(start+10, len(events)); i++ {
		e := events[i]
		request := "-"
		if e.Request > 0 {
			request = strconv.FormatUint(uint64(e.Request), 10)
		}
		elapsed := float64(e.MonotonicNS-events[0].MonotonicNS) / 1e6
		left := fmt.Sprintf("%4d %10.3f   ", e.Sequence, elapsed)
		role := fmt.Sprintf("%-12s", e.Process)
		right := fmt.Sprintf("%4s    %-23s %s", request, e.Kind, eventDetail(e))
		if i == cursor {
			fmt.Fprintln(t, t.paint("1;97;44", fmt.Sprintf("> %-76s", left+role+right)))
		} else {
			fmt.Fprintf(t, "  %s%s%s\n", left, t.paint(colors[e.Process], role), right)
		}
	}
}

func (t terminal) summary(r evidence.Report) {
	config := r.Manifest.Config
	timeout := "disabled"
	if config.SensorTimeoutMS != 0 {
		timeout = fmt.Sprintf("%d ms", config.SensorTimeoutMS)
	}
	fmt.Fprintf(t, "IPC timeout  %s     Deadline  %d ms     Injected delay  %d ms\n\n", timeout, config.DeadlineMS, config.SensorDelayMS)
	for _, check := range r.Assertions {
		color := "92"
		if check.Result != "pass" {
			color = "93"
		}
		fmt.Fprintf(t, "%s   %s\n", t.paint(color, fmt.Sprintf("%-7s", strings.ToUpper(check.Result))), check.Name)
	}
	if !r.Complete {
		fmt.Fprintln(t, t.paint("91", "Durations unavailable. Review the original report for capture errors."))
		return
	}
	if w := r.Wait; w != nil {
		fmt.Fprintf(t, "\nRequest #%d   Inferred %s wait   %s\n", w.Request, w.Phase, w.Flag)
		fmt.Fprintf(t, "Event IDs in time order    %v\n", w.Sequences)
	}
	fmt.Fprintln(t)
	metric := func(name string, value *uint64) {
		duration := "unavailable"
		if value != nil {
			duration = fmt.Sprintf("%.3f ms", float64(*value)/1e6)
		}
		fmt.Fprintf(t, "%-35s %s\n", name, t.paint("96", duration))
	}
	m := r.Metrics
	metric("Fault to detection", m.FaultToDetection)
	metric("Detection to stop acknowledgment", m.DetectionToStop)
	metric("Fault to stop acknowledgment", m.FaultToStop)
	metric("Fault to motion stop", m.FaultToMotionStop)
	metric("Detection to recovery readiness", m.Recovery)
	if m.Deadlines != nil {
		fmt.Fprintf(t, "Deadline misses                     %d / %d observed, %d unknown\n", m.Deadlines.Misses, m.Deadlines.Observed, m.Deadlines.Unknown)
	}
}
