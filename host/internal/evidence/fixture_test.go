package evidence

import (
	"bytes"
	"encoding/json"
	"os"
	"reflect"
	"testing"
)

// The bundled playback is also downloadable. Keep its JSON compatible with
// offline reanalysis and check the fixture never acquires native provenance.
func TestWorkbenchFixtureRoundTrip(t *testing.T) {
	raw, err := os.ReadFile("../../../web/src/fixture.json")
	if err != nil {
		t.Fatal(err)
	}
	var source Report
	if err := decode(raw, &source); err != nil {
		t.Fatal(err)
	}
	if source.Manifest.Source != "fixture" || source.Manifest.Validate() != nil {
		t.Fatal("expected a valid synthetic manifest")
	}
	var lines bytes.Buffer
	encoder := json.NewEncoder(&lines)
	for _, event := range source.Events {
		if err := encoder.Encode(event); err != nil {
			t.Fatal(err)
		}
	}
	events, err := ReadEvents(&lines, source.Manifest.RunID)
	if err != nil {
		t.Fatal(err)
	}
	result := Analyze(source.Manifest, events)
	if !result.Complete || !reflect.DeepEqual(result, source) {
		t.Fatalf("playback differs from offline evidence: %+v / %+v", result.Assertions, result.Metrics)
	}
}
