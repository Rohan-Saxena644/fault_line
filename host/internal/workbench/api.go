package workbench

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"sync"
	"time"

	"faultline/internal/evidence"
	"faultline/internal/runner"
)

type API struct {
	ctx     context.Context
	conn    runner.Connection
	options runner.Options
	run     func(context.Context, runner.Connection, runner.Options) (runner.Result, error)

	mu     sync.Mutex
	active *job
	last   *job
}

type job struct {
	id       string
	started  time.Time
	manual   bool
	commands chan string
	seen     map[uint32]string
	err      string
	done     chan struct{}
}

type runRequest struct {
	Scenario string `json:"scenario"`
	Profile  string `json:"profile"`
	Manual   bool   `json:"manual"`
	LimitMS  uint32 `json:"limit_ms"`
	DelayMS  uint32 `json:"delay_ms"`
	LeaseMS  uint32 `json:"lease_ms"`
}

type snapshot struct {
	RunID      string             `json:"run_id"`
	Status     string             `json:"status"`
	Recorded   bool               `json:"recorded"`
	Manual     bool               `json:"manual,omitempty"`
	Started    *time.Time         `json:"started_at,omitempty"`
	Telemetry  *time.Time         `json:"last_event_written_at,omitempty"`
	LastSeq    uint32             `json:"last_seq"`
	Events     []evidence.Event   `json:"events"`
	Manifest   *evidence.Manifest `json:"manifest,omitempty"`
	Error      string             `json:"error,omitempty"`
	TraceError string             `json:"trace_error,omitempty"`
}

func New(ctx context.Context, conn runner.Connection, options runner.Options) *API {
	return &API{ctx: ctx, conn: conn, options: options, run: runner.Run}
}

func IsLoopback(host string) bool {
	if host == "localhost" {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

func (a *API) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/target", a.target)
	mux.HandleFunc("GET /api/campaigns", a.campaigns)
	mux.HandleFunc("GET /api/campaigns/{suite}/report", a.campaignReport)
	mux.HandleFunc("GET /api/runs", a.list)
	mux.HandleFunc("POST /api/runs", a.start)
	mux.HandleFunc("GET /api/runs/active", a.activeRun)
	mux.HandleFunc("GET /api/runs/{run}", a.snapshot)
	mux.HandleFunc("GET /api/runs/{run}/export", a.export)
	mux.HandleFunc("POST /api/runs/{run}/commands", a.command)
	serveWorkbench(mux, workbenchAssets())
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		host, _, err := net.SplitHostPort(r.Host)
		if err != nil {
			host = r.Host
		}
		if !IsLoopback(host) {
			problem(w, http.StatusForbidden, "use a loopback address")
			return
		}
		if origin := r.Header.Get("Origin"); origin != "" {
			page, err := url.Parse(origin)
			if err != nil || page.Host != r.Host || page.Scheme != "http" {
				problem(w, http.StatusForbidden, "use the same origin")
				return
			}
		}
		w.Header().Set("Cache-Control", "no-store")
		mux.ServeHTTP(w, r)
	})
}

func (a *API) Wait(ctx context.Context) error {
	a.mu.Lock()
	active := a.active
	a.mu.Unlock()
	if active == nil {
		return nil
	}
	select {
	case <-active.done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func jsonResponse(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}

func problem(w http.ResponseWriter, status int, message string) {
	jsonResponse(w, status, map[string]string{"error": message})
}

func body(w http.ResponseWriter, r *http.Request, destination any) bool {
	media, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || media != "application/json" {
		problem(w, http.StatusUnsupportedMediaType, "send an application/json body")
		return false
	}
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 2048))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(destination); err != nil || decoder.Decode(new(json.RawMessage)) != io.EOF {
		problem(w, http.StatusBadRequest, "invalid request body")
		return false
	}
	return true
}

func (a *API) target(w http.ResponseWriter, r *http.Request) {
	if a.conn.Destination == "" {
		jsonResponse(w, http.StatusOK, map[string]any{"connected": false, "error": "No QNX SSH target configured."})
		return
	}
	target, err := a.conn.Check(r.Context())
	if err != nil {
		jsonResponse(w, http.StatusOK, map[string]any{"connected": false, "error": err.Error()})
		return
	}
	jsonResponse(w, http.StatusOK, map[string]any{"connected": true, "target": target})
}

func (a *API) start(w http.ResponseWriter, r *http.Request) {
	var request runRequest
	if !body(w, r, &request) {
		return
	}
	options := a.options
	options.Scenario, options.Profile, options.Manual = request.Scenario, request.Profile, request.Manual
	options.Config = runner.Defaults(request.Scenario, request.Profile)
	if request.LimitMS != 0 {
		options.Config.RunLimitMS = request.LimitMS
	}
	if request.DelayMS != 0 {
		options.Config.SensorDelayMS = request.DelayMS
	}
	if request.LeaseMS != 0 {
		options.Config.LeaseMS = request.LeaseMS
	}
	if err := options.Validate(); err != nil {
		problem(w, http.StatusBadRequest, err.Error())
		return
	}
	id, err := runner.NewRunID()
	if err != nil {
		problem(w, http.StatusInternalServerError, "could not allocate a run ID")
		return
	}
	a.mu.Lock()
	if a.active != nil || a.ctx.Err() != nil {
		a.mu.Unlock()
		problem(w, http.StatusConflict, "a run is active or the server is shutting down")
		return
	}
	current := &job{id: id, started: time.Now().UTC(), manual: options.Manual, commands: make(chan string, 8), seen: make(map[uint32]string), done: make(chan struct{})}
	a.active = current
	a.mu.Unlock()
	options.RunID, options.Commands = id, current.commands
	go a.execute(current, options)
	w.Header().Set("Location", "/api/runs/"+id)
	jsonResponse(w, http.StatusAccepted, map[string]string{"run_id": id, "status": "live"})
}

func (a *API) execute(current *job, options runner.Options) {
	result, err := a.run(a.ctx, a.conn, options)
	if err == nil {
		err = runner.Failure(result.Report)
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if err != nil {
		current.err = err.Error()
	}
	a.active, a.last = nil, current
	close(current.done)
}

func (a *API) activeRun(w http.ResponseWriter, r *http.Request) {
	a.mu.Lock()
	var id string
	if a.active != nil {
		id = a.active.id
	}
	a.mu.Unlock()
	jsonResponse(w, http.StatusOK, map[string]string{"run_id": id})
}

func validRunID(id string) bool {
	if len(id) != 32 {
		return false
	}
	_, err := hex.DecodeString(id)
	return err == nil
}

func (a *API) command(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("run")
	var request struct {
		ID     uint32 `json:"command_id"`
		Action string `json:"action"`
	}
	if !validRunID(id) {
		problem(w, http.StatusNotFound, "unknown run")
		return
	}
	if !body(w, r, &request) {
		return
	}
	if request.ID == 0 || (request.Action != "delay" && request.Action != "rearm" && request.Action != "stop") {
		problem(w, http.StatusBadRequest, "unknown command or missing command ID")
		return
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	current := a.active
	if current == nil || current.id != id {
		current = a.last
	}
	if current == nil || current.id != id {
		problem(w, http.StatusNotFound, "unknown run")
		return
	}
	if previous, ok := current.seen[request.ID]; ok {
		if previous != request.Action {
			problem(w, http.StatusConflict, "command ID already used for a different action")
		} else {
			jsonResponse(w, http.StatusAccepted, map[string]bool{"duplicate": true})
		}
		return
	}
	if a.active != current || len(current.seen) == 64 {
		problem(w, http.StatusConflict, "run is closed or command limit reached")
		return
	}
	select {
	case current.commands <- request.Action:
		current.seen[request.ID] = request.Action
		jsonResponse(w, http.StatusAccepted, map[string]bool{"duplicate": false})
	default:
		problem(w, http.StatusTooManyRequests, "command queue is full")
	}
}

func (a *API) snapshot(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("run")
	if !validRunID(id) {
		problem(w, http.StatusNotFound, "unknown run")
		return
	}
	var after uint64
	if value := r.URL.Query().Get("after"); value != "" {
		var err error
		after, err = strconv.ParseUint(value, 10, 32)
		if err != nil {
			problem(w, http.StatusBadRequest, "invalid after sequence")
			return
		}
	}
	s := snapshot{RunID: id, Status: "ended", Events: []evidence.Event{}}
	directory := runDirectory(a.options.Directory, id)
	manifest, _ := readManifest(directory)
	s.Manifest = manifest
	s.Recorded = manifest != nil
	a.mu.Lock()
	if a.active != nil && a.active.id == id {
		s.Status, s.Recorded, s.Started = "live", false, &a.active.started
		s.Manual = a.active.manual
	} else if a.last != nil && a.last.id == id {
		s.Error, s.Started = a.last.err, &a.last.started
	}
	a.mu.Unlock()
	if s.Manifest == nil && s.Started == nil {
		problem(w, http.StatusNotFound, "unknown run")
		return
	}
	if file, err := os.Open(filepath.Join(directory, "events.ndjson")); err == nil {
		if info, err := file.Stat(); err == nil && info.Size() > 0 {
			modified := info.ModTime().UTC()
			s.Telemetry = &modified
		}
		events, err := evidence.ReadEvents(file, id)
		if err != nil {
			s.TraceError = err.Error()
		}
		_ = file.Close()
		for _, event := range events {
			s.LastSeq = event.Sequence
			if uint64(event.Sequence) > after {
				s.Events = append(s.Events, event)
			}
		}
	}
	jsonResponse(w, http.StatusOK, s)
}

func readManifest(directory string) (*evidence.Manifest, error) {
	file, err := os.Open(filepath.Join(directory, "manifest.json"))
	if err != nil {
		return nil, err
	}
	defer file.Close()
	manifest, err := evidence.ReadManifest(file)
	if err != nil {
		return nil, err
	}
	return &manifest, nil
}

func (a *API) list(w http.ResponseWriter, r *http.Request) {
	directories, err := recordingDirectories(a.options.Directory)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		problem(w, http.StatusInternalServerError, "could not read saved runs")
		return
	}
	runs := make([]*evidence.Manifest, 0)
	seen := make(map[string]bool)
	for _, directory := range directories {
		id := filepath.Base(directory)
		if manifest, err := readManifest(directory); err == nil && manifest.RunID == id && !seen[id] {
			runs = append(runs, manifest)
			seen[id] = true
		}
	}
	jsonResponse(w, http.StatusOK, runs)
}

func (a *API) export(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("run")
	if !validRunID(id) {
		problem(w, http.StatusNotFound, "unknown run")
		return
	}
	file, err := os.Open(filepath.Join(runDirectory(a.options.Directory, id), "report.json"))
	if err != nil {
		problem(w, http.StatusNotFound, "report is unavailable")
		return
	}
	defer file.Close()
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Content-Disposition", "attachment; filename=faultline-"+id+".json")
	_, _ = io.Copy(w, file)
}
