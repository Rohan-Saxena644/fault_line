package evidence

func findEvent(events []Event, kind string, before Event, predicate func(Event) bool) Event {
	for _, e := range events {
		if e.Kind == kind && observedBefore(e, before) && (predicate == nil || predicate(e)) {
			return e
		}
	}
	return Event{}
}

func scenarioFault(scenario string, events []Event, cleanup Event) Event {
	switch scenario {
	case "delayed-reply":
		return findEvent(events, "fault_applied", cleanup, nil)
	case "delayed-receive":
		return findEvent(events, "receive_paused", cleanup, nil)
	case "sensor-termination", "stale-reading":
		return findEvent(events, "sensor_terminated", cleanup, nil)
	case "controller-termination":
		return findEvent(events, "controller_terminated", cleanup, nil)
	default:
		return Event{}
	}
}

func measureExtended(m Manifest, events []Event, requests map[uint32]*requestTrace, cleanup Event, metrics Metrics) (Metrics, string) {
	fault := scenarioFault(m.Scenario, events, cleanup)
	if fault.Sequence == 0 {
		return metrics, "fail"
	}
	if m.Scenario == "controller-termination" {
		if elapsed, overrun, ok := observedWatchdog(events, requests, fault, cleanup, uint64(m.Config.LeaseMS)*nsPerMS); ok {
			metrics.FaultToMotionStop, metrics.WatchdogOverrun = &elapsed, &overrun
			return metrics, "pass"
		}
		return metrics, "fail"
	}
	request := requests[fault.Request]
	if request == nil {
		return metrics, "fail"
	}
	if m.Scenario == "delayed-receive" {
		resume := findEvent(events, "receive_resumed", cleanup, func(e Event) bool {
			return e.Request == fault.Request && sameProcess(e, fault)
		})
		if request.received.Sequence != 0 || !observedBefore(fault, request.started) || !observedBefore(request.result, resume) {
			return metrics, "fail"
		}
		return measureApplicationStop(metrics, request, fault, "request_timeout", cleanup)
	}
	if !observedBefore(request.received, request.fault) || !sameProcess(request.fault, request.received) ||
		fault.TargetPID != request.fault.PID || !observedBefore(request.fault, fault) ||
		(request.result.IPCError != "ESRCH" && request.result.IPCError != "EBADF") {
		return metrics, "fail"
	}
	measured, result := measureApplicationStop(metrics, request, fault, "sensor_unavailable", cleanup)
	if result == "pass" && !observedReplacement(m, events, request, fault, cleanup) {
		return measured, "fail"
	}
	return measured, result
}

func observedReplacement(m Manifest, events []Event, request *requestTrace, fault, cleanup Event) bool {
	exited := findEvent(events, "process_exited", cleanup, func(e Event) bool {
		return sameProcess(request.fault, e) && e.PID == fault.TargetPID && e.Signal == fault.Signal && observedBefore(fault, e)
	})
	if exited.Sequence == 0 || !observedBefore(request.stopped, request.ready) || !observedBefore(request.ready, cleanup) {
		return false
	}
	replacement := findEvent(events, "process_ready", request.ready, func(e Event) bool {
		return e.Process == "sensor" && e.Generation > exited.Generation && observedBefore(exited, e)
	})
	if replacement.Sequence == 0 {
		return false
	}
	connected := findEvent(events, "sensor_connected", request.ready, func(e Event) bool {
		return e.ReadingGen == replacement.Generation && sameProcess(request.started, e) && observedBefore(replacement, e)
	})
	fresh := findEvent(events, "sensor_reply", request.ready, func(e Event) bool {
		return e.ReadingGen == replacement.Generation && e.ReadingSeq > 0 && sameProcess(request.started, e) &&
			observedBefore(connected, e) && observedBefore(request.stopped, e)
	})
	if connected.Sequence == 0 || fresh.Sequence == 0 {
		return false
	}
	if m.Scenario != "stale-reading" {
		return true
	}
	sent := findEvent(events, "stale_sent", fresh, func(e Event) bool {
		return sameProcess(e, replacement) && e.ReadingGen == exited.Generation && observedBefore(connected, e)
	})
	retired := findEvent(events, "sensor_reply", fault, func(e Event) bool {
		return e.ReadingGen == sent.ReadingGen && e.ReadingSeq == sent.ReadingSeq && e.SampledAt == sent.SampledAt &&
			sameProcess(request.started, e)
	})
	rejected := findEvent(events, "stale_rejected", fresh, func(e Event) bool {
		return sameProcess(request.started, e) && e.Request == sent.Request && e.ReadingGen == sent.ReadingGen &&
			e.ReadingSeq == sent.ReadingSeq && e.SampledAt == sent.SampledAt && observedBefore(sent, e)
	})
	return sent.Sequence != 0 && retired.Sequence != 0 && rejected.Sequence != 0
}

func observedWatchdog(events []Event, requests map[uint32]*requestTrace, fault, cleanup Event, leaseDuration uint64) (elapsed, overrun uint64, ok bool) {
	stop := findEvent(events, "watchdog_expired", cleanup, func(e Event) bool { return observedBefore(fault, e) })
	exit := findEvent(events, "process_exited", stop, func(e Event) bool {
		return e.Process == "controller" && e.PID == fault.TargetPID && e.Signal == fault.Signal && observedBefore(fault, e)
	})
	if stop.Sequence == 0 || exit.Sequence == 0 || stop.LeaseDeadline < fault.MonotonicNS || stop.MonotonicNS < stop.LeaseDeadline {
		return 0, 0, false
	}
	var lastLease Event
	var movingBefore, stoppedAfter bool
	for _, e := range events {
		if !observedBefore(e, cleanup) {
			continue
		}
		switch e.Kind {
		case "lease_granted":
			if !sameProcess(stop, e) || !observedBefore(e, fault) ||
				!leaseMatchesReading(requests[e.Request], e, exit, leaseDuration) {
				return 0, 0, false
			}
			if lastLease.Sequence == 0 || observedBefore(lastLease, e) {
				lastLease = e
			}
		case "stop_request", "actuator_stop_ack", "rearm_accepted":
			return 0, 0, false
		case "actuator_state":
			if e.Moving == nil || !sameProcess(stop, e) {
				continue
			}
			movingBefore = movingBefore || (*e.Moving && observedBefore(e, fault))
			if observedBefore(stop, e) {
				if *e.Moving {
					return 0, 0, false
				}
				stoppedAfter = true
			}
		}
	}
	if lastLease.Request != stop.Request || lastLease.LeaseDeadline != stop.LeaseDeadline || !movingBefore || !stoppedAfter {
		return 0, 0, false
	}
	return stop.MonotonicNS - fault.MonotonicNS, stop.MonotonicNS - stop.LeaseDeadline, true
}

func observedWatchdogWhileBlocked(events []Event, requests map[uint32]*requestTrace, fault *requestTrace, leaseDuration uint64) (elapsed, overrun uint64, ok bool) {
	stop := findEvent(events, "watchdog_expired", fault.result, func(e Event) bool {
		return observedBefore(fault.fault, e) && e.LeaseDeadline >= fault.fault.MonotonicNS && e.MonotonicNS >= e.LeaseDeadline
	})
	if stop.Sequence == 0 {
		return 0, 0, false
	}
	var lastLease Event
	var movingBefore, stoppedDuring bool
	for _, e := range events {
		if !observedBefore(e, fault.result) {
			continue
		}
		switch e.Kind {
		case "lease_granted":
			if !sameProcess(stop, e) || !observedBefore(e, fault.started) ||
				!leaseMatchesReading(requests[e.Request], e, fault.started, leaseDuration) {
				return 0, 0, false
			}
			if lastLease.Sequence == 0 || observedBefore(lastLease, e) {
				lastLease = e
			}
		case "stop_request", "actuator_stop_ack":
			return 0, 0, false
		case "actuator_state":
			if e.Moving == nil || !sameProcess(stop, e) {
				continue
			}
			movingBefore = movingBefore || (*e.Moving && observedBefore(e, fault.fault))
			if observedBefore(stop, e) {
				if *e.Moving {
					return 0, 0, false
				}
				stoppedDuring = true
			}
		}
	}
	if lastLease.Request != stop.Request || lastLease.LeaseDeadline != stop.LeaseDeadline || !movingBefore || !stoppedDuring {
		return 0, 0, false
	}
	return stop.MonotonicNS - fault.fault.MonotonicNS, stop.MonotonicNS - stop.LeaseDeadline, true
}

func leaseMatchesReading(request *requestTrace, grant, controller Event, duration uint64) bool {
	return request != nil && request.result.Kind == "sensor_reply" && sameProcess(request.result, controller) &&
		observedBefore(request.result, grant) && request.result.ReadingGen == grant.ReadingGen &&
		request.result.ReadingSeq == grant.ReadingSeq && request.result.SampledAt == grant.SampledAt &&
		grant.LeaseDeadline > grant.SampledAt && grant.LeaseDeadline-grant.SampledAt == duration
}
