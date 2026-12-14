package workbench

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"faultline/internal/evidence"
	"faultline/internal/runner"
)

func request(handler http.Handler, method, path, data string) *httptest.ResponseRecorder {
	w := httptest.NewRecorder()
	r := httptest.NewRequest(method, "http://127.0.0.1:4310"+path, strings.NewReader(data))
	r.Header.Set("Content-Type", "application/json")
	handler.ServeHTTP(w, r)
	return w
}

func TestOperatorCommandsAreIdempotent(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	a := New(ctx, runner.Connection{}, runner.Options{Directory: t.TempDir()})
	started := make(chan runner.Options, 1)
	release := make(chan struct{})
	a.run = func(ctx context.Context, _ runner.Connection, opts runner.Options) (runner.Result, error) {
		started <- opts
		select {
		case <-release:
		case <-ctx.Done():
		}
		return runner.Result{Report: evidence.Report{Complete: true}}, nil
	}
	handler := a.Handler()
	payload := `{"scenario":"delayed-reply","profile":"protected","manual":true,"limit_ms":8000}`
	created := request(handler, http.MethodPost, "/api/runs", payload)
	if created.Code != http.StatusAccepted {
		t.Fatalf("start: %d %s", created.Code, created.Body.String())
	}
	var options runner.Options
	select {
	case options = <-started:
	case <-ctx.Done():
		t.Fatal("run did not start")
	}
	path := "/api/runs/" + options.RunID
	if response := request(handler, http.MethodGet, path, ""); !strings.Contains(response.Body.String(), `"recorded":false`) ||
		!strings.Contains(response.Body.String(), `"manual":true`) {
		t.Fatalf("run not marked live: %s", response.Body.String())
	}
	if response := request(handler, http.MethodGet, "/api/runs/active", ""); !strings.Contains(response.Body.String(), options.RunID) {
		t.Fatalf("active run not discoverable: %s", response.Body)
	}
	if second := request(handler, http.MethodPost, "/api/runs", payload); second.Code != http.StatusConflict {
		t.Fatalf("parallel run accepted: %s", second.Body.String())
	}
	command := `{"command_id":1,"action":"delay"}`
	accepted := request(handler, http.MethodPost, path+"/commands", command)
	duplicate := request(handler, http.MethodPost, path+"/commands", command)
	conflict := request(handler, http.MethodPost, path+"/commands", `{"command_id":1,"action":"stop"}`)
	if accepted.Code != http.StatusAccepted || duplicate.Code != http.StatusAccepted || conflict.Code != http.StatusConflict ||
		!strings.Contains(duplicate.Body.String(), `"duplicate":true`) || len(options.Commands) != 1 || <-options.Commands != "delay" {
		t.Fatalf("unexpected command behavior: %s %s %s", accepted.Body, duplicate.Body, conflict.Body)
	}
	close(release)
	if err := a.Wait(ctx); err != nil {
		t.Fatal(err)
	}
	if response := request(handler, http.MethodGet, "/api/runs/active", ""); !strings.Contains(response.Body.String(), `"run_id":""`) {
		t.Fatalf("finished run still active: %s", response.Body)
	}
	ended := request(handler, http.MethodPost, path+"/commands", `{"command_id":2,"action":"stop"}`)
	if ended.Code != http.StatusConflict {
		t.Fatalf("ended run accepted a new command: %s", ended.Body)
	}
}

func TestRecordedRunPreservesTargetTimestamp(t *testing.T) {
	id := strings.Repeat("a", 32)
	root := t.TempDir()
	dir := filepath.Join(root, "acceptance-test", id)
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	m := evidence.Manifest{Schema: 1, RunID: id, Source: "fixture", Scenario: "healthy", Profile: "protected", Config: runner.Defaults("healthy", "protected")}
	if err := runner.WriteJSON(filepath.Join(dir, "manifest.json"), m); err != nil {
		t.Fatal(err)
	}
	const monoNS = 9007199254740997
	event := evidence.Event{RunID: id, Process: "supervisor", PID: 1, Generation: 1, Sequence: 1, Kind: "run_started", MonotonicNS: monoNS}
	if err := runner.WriteJSON(filepath.Join(dir, "report.json"), evidence.Analyze(m, []evidence.Event{event})); err != nil {
		t.Fatal(err)
	}
	line, err := json.Marshal(event)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "events.ndjson"), append(line, '\n'), 0600); err != nil {
		t.Fatal(err)
	}
	handler := New(context.Background(), runner.Connection{}, runner.Options{Directory: root}).Handler()
	if response := request(handler, http.MethodGet, "/api/runs", ""); !strings.Contains(response.Body.String(), id) {
		t.Fatalf("acceptance recording missing from list: %s", response.Body)
	}
	path := "/api/runs/" + id
	recorded := request(handler, http.MethodGet, path, "")
	var playback snapshot
	if err := json.NewDecoder(recorded.Body).Decode(&playback); err != nil || !playback.Recorded || playback.Status != "ended" ||
		len(playback.Events) != 1 || playback.Events[0].MonotonicNS != monoNS || playback.Manifest.Source != "fixture" {
		t.Fatalf("unexpected playback: %+v (%v)", playback, err)
	}
	export := request(handler, http.MethodGet, path+"/export", "")
	if export.Code != http.StatusOK || !strings.Contains(export.Body.String(), `"complete": false`) {
		t.Fatalf("incomplete report export: %s", export.Body)
	}
	if err := os.WriteFile(filepath.Join(dir, "events.ndjson"), append(line, []byte("\n{bad event}\n")...), 0600); err != nil {
		t.Fatal(err)
	}
	if response := request(handler, http.MethodGet, path, ""); !strings.Contains(response.Body.String(), `"trace_error":`) {
		t.Fatalf("malformed event was not exposed: %s", response.Body)
	}
}

func TestRemoteOriginsAndInvalidBodies(t *testing.T) {
	handler := New(context.Background(), runner.Connection{}, runner.Options{}).Handler()
	for _, origin := range []string{"http://attacker.invalid", "http://127.0.0.1:4330"} {
		req := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:4310/api/runs", nil)
		req.Header.Set("Origin", origin)
		res := httptest.NewRecorder()
		handler.ServeHTTP(res, req)
		if res.Code != http.StatusForbidden {
			t.Fatalf("accepted a different origin %q", origin)
		}
	}
	invalid := request(handler, http.MethodPost, "/api/runs", `{"scenario":"healthy","profile":"protected","delay_ms":300}`)
	if invalid.Code != http.StatusBadRequest {
		t.Fatalf("accepted invalid scenario options: %s", invalid.Body)
	}
}

func TestCampaignReportDownload(t *testing.T) {
	root := t.TempDir()
	dir, err := os.MkdirTemp(root, "acceptance-")
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "acceptance.html")
	if err := os.WriteFile(path, []byte("<title>Test report</title>"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(dir, filepath.Join(root, "acceptance-99999999999")); err != nil {
		t.Fatal(err)
	}
	api := New(context.Background(), runner.Connection{}, runner.Options{Directory: root}).Handler()
	list := request(api, http.MethodGet, "/api/campaigns", "")
	var files []campaignFile
	if err := json.Unmarshal(list.Body.Bytes(), &files); err != nil || len(files) != 1 || files[0].Name != filepath.Base(dir) {
		t.Fatalf("unexpected campaign listing %s: %v", list.Body, err)
	}
	url := "/api/campaigns/" + files[0].Name + "/report"
	page := request(api, http.MethodGet, url, "")
	if page.Code != http.StatusOK || page.Body.String() != "<title>Test report</title>" ||
		!strings.HasPrefix(page.Header().Get("Content-Disposition"), "attachment;") {
		t.Fatalf("expected HTML attachment: %v", page)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(root, "private"), path); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "private"), []byte("private"), 0600); err != nil {
		t.Fatal(err)
	}
	if response := request(api, http.MethodGet, url, ""); response.Code != http.StatusNotFound {
		t.Fatal("served a symlink as a campaign")
	}
}
