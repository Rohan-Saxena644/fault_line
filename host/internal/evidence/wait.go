package evidence

// IPCWait describes the application evidence for a MsgSend wait. These
// events cannot establish the thread's actual kernel state at expiry.
type IPCWait struct {
	Request   uint32   `json:"request_id"`
	Phase     string   `json:"phase"`
	Flag      string   `json:"timer_flag"`
	Sequences []uint32 `json:"evidence_seq"`
}

// Called only after trace validation. The two controlled delay experiments
// have one injection. Do not infer SEND from an absent receive alone.
func inferWait(m Manifest, events []Event, requests map[uint32]*requestTrace, cleanup Event) *IPCWait {
	if m.Config.SensorTimeoutMS == 0 || (m.Scenario != "delayed-reply" && m.Scenario != "delayed-receive") {
		return nil
	}
	var delay, resume Event
	for _, e := range events {
		switch e.Kind {
		case "fault_applied", "receive_paused":
			if delay.Sequence != 0 {
				return nil
			}
			delay = e
		case "receive_resumed":
			if resume.Sequence != 0 {
				return nil
			}
			resume = e
		}
	}
	r := requests[delay.Request]
	if r == nil || r.result.Kind != "request_timeout" || !observedBefore(r.result, cleanup) {
		return nil
	}
	var phase string
	var chain []Event
	switch m.Scenario {
	case "delayed-reply":
		if delay.Kind != "fault_applied" || !sameProcess(r.received, delay) || resume.Sequence != 0 {
			return nil
		}
		phase = "REPLY"
		chain = []Event{r.started, r.received, delay, r.result}
	case "delayed-receive":
		if delay.Kind != "receive_paused" || r.received.Sequence != 0 || !sameProcess(delay, resume) ||
			resume.Request != delay.Request || !observedBefore(resume, cleanup) {
			return nil
		}
		phase = "SEND"
		chain = []Event{delay, r.started, r.result, resume}
	}
	wait := &IPCWait{Request: delay.Request, Phase: phase, Flag: "_NTO_TIMEOUT_" + phase}
	for i, e := range chain {
		if i > 0 && !observedBefore(chain[i-1], e) {
			return nil
		}
		wait.Sequences = append(wait.Sequences, e.Sequence)
	}
	return wait
}
