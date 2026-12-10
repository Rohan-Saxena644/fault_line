package evidence

func observedRearm(manifest Manifest, events []Event, requests map[uint32]*requestTrace, start, cleanup Event) bool {
	var accepted, rearmed Event
	for _, event := range events {
		if !observedBefore(event, cleanup) {
			continue
		}
		switch event.Kind {
		case "rearm_accepted":
			if accepted.Sequence != 0 {
				return false
			}
			accepted = event
		case "rearmed":
			if rearmed.Sequence != 0 {
				return false
			}
			rearmed = event
		}
	}
	request := requests[accepted.Request]
	result := "request_timeout"
	if manifest.Scenario == "sensor-termination" || manifest.Scenario == "stale-reading" {
		result = "sensor_unavailable"
	}
	if request == nil || request.fault.Sequence == 0 || request.result.Kind != result ||
		accepted.Request != rearmed.Request || !sameProcess(accepted, start) || !sameProcess(rearmed, request.started) ||
		!observedBefore(request.stopped, request.ready) || !observedBefore(request.ready, accepted) ||
		!observedBefore(accepted, rearmed) {
		return false
	}

	var rejectedEarly, lateReply, held, moved bool
	var initial, confirmed Event
	for _, event := range events {
		if !observedBefore(event, cleanup) || !observedBefore(request.stopped, event) {
			continue
		}
		switch event.Kind {
		case "rearm_rejected":
			rejectedEarly = rejectedEarly || (event.Request == accepted.Request && sameProcess(event, start) &&
				observedBefore(event, request.ready))
		case "late_reply":
			lateReply = lateReply || (event.Request == accepted.Request && sameProcess(event, request.fault) &&
				observedBefore(event, request.ready))
		case "sensor_reply":
			if event.ReadingSeq == 0 || event.ReadingGen == 0 || !sameProcess(event, request.started) || !observedBefore(event, rearmed) {
				continue
			}
			if observedBefore(event, request.ready) {
				if initial.Sequence == 0 || observedBefore(initial, event) {
					initial = event
				}
			} else if confirmed.Sequence == 0 || observedBefore(confirmed, event) {
				confirmed = event
			}
		case "actuator_state":
			if event.Moving == nil || !sameProcess(event, request.stopped) {
				continue
			}
			if observedBefore(event, accepted) {
				if *event.Moving {
					return false
				}
				held = held || event.MonotonicNS >= request.ready.MonotonicNS+RearmHoldNS
			} else {
				moved = moved || *event.Moving
			}
		}
	}
	return rejectedEarly && (manifest.Scenario != "delayed-reply" || lateReply) && held && moved &&
		initial.Sequence != 0 && confirmed.Sequence != 0 &&
		initial.ReadingGen == confirmed.ReadingGen && confirmed.ReadingSeq > initial.ReadingSeq
}
