package runner

import "faultline/internal/evidence"

type rearmCheck struct {
	requestID uint32
	readyAt   uint64
	sentValid bool
}

func (r *rearmCheck) shouldRearm(e evidence.Event) bool {
	switch e.Kind {
	case "actuator_stop_ack":
		if r.requestID == 0 {
			r.requestID = e.Request
			return true
		}
	case "ready_to_rearm":
		if e.Request == r.requestID {
			r.readyAt = e.MonotonicNS
		}
	case "actuator_state":
		if !r.sentValid && r.readyAt != 0 && e.Moving != nil && !*e.Moving && e.MonotonicNS >= r.readyAt+evidence.RearmHoldNS {
			r.sentValid = true
			return true
		}
	}
	return false
}
