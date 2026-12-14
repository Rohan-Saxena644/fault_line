package evidence

import "testing"

func TestLimitsPreserveMissingAndFailedMeasurements(t *testing.T) {
	m := fixtureManifest("protected")
	zero, threshold, recovery := uint32(0), uint32(100), uint32(1118)
	m.Config.Assertions = &Limits{MaxMisses: &zero, MaxMotionMS: &threshold, MaxRecoveryMS: &recovery}
	if err := m.Validate(); err != nil {
		t.Fatal(err)
	}
	events := fixtureEvents("protected")
	r := Analyze(m, events)
	for i, want := range []string{"pass", "fail", "unknown", "pass"} {
		if r.Assertions[i].Result != want {
			t.Errorf("assertion %d: %+v", i, r.Assertions)
		}
	}
	r = Analyze(m, events, "capture interrupted")
	for _, check := range r.Assertions {
		if check.Result != "unknown" {
			t.Fatalf("unsupported measurement: %+v", check)
		}
	}
	m.Config.Assertions.MaxMotionMS = &zero
	if err := m.Validate(); err == nil {
		t.Fatal("accepted zero time limit")
	}
}
