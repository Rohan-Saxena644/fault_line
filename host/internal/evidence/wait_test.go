package evidence

import (
	"slices"
	"testing"
)

func TestInferReplyRequiresMatchingSensorAndCompleteTrace(t *testing.T) {
	m := fixtureManifest("protected")
	events := fixtureEvents("protected")
	w := Analyze(m, events).Wait
	if w == nil || w.Request != 2 || w.Phase != "REPLY" || w.Flag != "_NTO_TIMEOUT_REPLY" ||
		!slices.Equal(w.Sequences, []uint32{5, 6, 8, 7}) {
		t.Fatalf("expected REPLY in target time order, got %+v", w)
	}
	if Analyze(m, events, "collector failed").Wait != nil || Analyze(fixtureManifest("baseline"), fixtureEvents("baseline")).Wait != nil {
		t.Fatal("inferred a timeout from a broken capture or a baseline cutoff")
	}
	for _, change := range []func([]Event){
		func(e []Event) { e[7].Generation++ },
		func(e []Event) { e[5].MonotonicNS = e[6].MonotonicNS + 1 },
		func(e []Event) { e[7].Kind = "receive_paused" },
		func(e []Event) { e[5].Kind = "late_reply" },
	} {
		trace := fixtureEvents("protected")
		change(trace)
		if Analyze(m, trace).Wait != nil {
			t.Fatal("inferred timeout phase from ambiguous evidence")
		}
	}
}
