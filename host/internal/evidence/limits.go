package evidence

import (
	"errors"
	"fmt"
)

// Limits add checks to the built-in scenario assertions. Nil means unconfigured.
type Limits struct {
	MaxMisses     *uint32 `json:"max_deadline_misses,omitempty"`
	MaxMotionMS   *uint32 `json:"max_fault_to_motion_stop_ms,omitempty"`
	MaxRecoveryMS *uint32 `json:"max_recovery_ms,omitempty"`
}

func (l Limits) validate(scenario, profile string) error {
	if l == (Limits{}) {
		return errors.New("configure at least one assertion or omit assertions")
	}
	if l.MaxMisses != nil && *l.MaxMisses > maxEvents {
		return errors.New("max_deadline_misses exceeds the trace event limit")
	}
	for _, ms := range []*uint32{l.MaxMotionMS, l.MaxRecoveryMS} {
		if ms != nil && (*ms == 0 || *ms > 60000) {
			return errors.New("assertion durations must be 1–60000 ms")
		}
	}
	if (l.MaxMotionMS != nil || l.MaxRecoveryMS != nil) && (scenario == "healthy" || profile == "baseline") {
		return errors.New("stop and recovery limits require a protected or watchdog fault")
	}
	if l.MaxRecoveryMS != nil && scenario == "controller-termination" {
		return errors.New("controller termination has no recovery readiness measurement")
	}
	return nil
}

func (r *Report) checkLimits() {
	l := r.Manifest.Config.Assertions
	if l == nil {
		return
	}
	if l.MaxMisses != nil {
		status := "unknown"
		if d := r.Metrics.Deadlines; d != nil && d.Observed > 0 {
			if d.Misses > int(*l.MaxMisses) {
				status = "fail"
			} else if d.Unknown == 0 {
				status = "pass"
			}
		}
		r.Assertions = append(r.Assertions, Assertion{fmt.Sprintf("deadline misses ≤ %d", *l.MaxMisses), status})
	}
	duration := func(name string, limit *uint32, observed *uint64) {
		if limit == nil {
			return
		}
		status := "unknown"
		if observed != nil {
			status = "pass"
			if *observed > uint64(*limit)*nsPerMS {
				status = "fail"
			}
		}
		r.Assertions = append(r.Assertions, Assertion{fmt.Sprintf("%s ≤ %d ms", name, *limit), status})
	}
	duration("fault to motion stop", l.MaxMotionMS, r.Metrics.FaultToMotionStop)
	duration("recovery readiness", l.MaxRecoveryMS, r.Metrics.Recovery)
}
