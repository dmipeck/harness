package main

import (
	"os"
	"path/filepath"
	"sync"
	"testing"
)

// yoloEvents records the shell events a YOLO mode test needs to observe.
type yoloEvents struct {
	mu       sync.Mutex
	requests []shellRequestEvent
	results  []shellResultEvent
}

func newYoloEvents() *yoloEvents {
	return &yoloEvents{}
}

func (e *yoloEvents) emit(name string, data any) {
	e.mu.Lock()
	defer e.mu.Unlock()
	switch name {
	case eventShellRequest:
		e.requests = append(e.requests, data.(shellRequestEvent))
	case eventShellResult:
		e.results = append(e.results, data.(shellResultEvent))
	}
}

func (e *yoloEvents) requestCount() int {
	e.mu.Lock()
	defer e.mu.Unlock()
	return len(e.requests)
}

func (e *yoloEvents) lastRequest() shellRequestEvent {
	e.mu.Lock()
	defer e.mu.Unlock()
	if len(e.requests) == 0 {
		return shellRequestEvent{}
	}
	return e.requests[len(e.requests)-1]
}

func (e *yoloEvents) lastResult() shellResultEvent {
	e.mu.Lock()
	defer e.mu.Unlock()
	if len(e.results) == 0 {
		return shellResultEvent{}
	}
	return e.results[len(e.results)-1]
}

func TestYOLOModeRunsShellRequestWithoutDecision(t *testing.T) {
	stream := &fakeToolStream{steps: []fakeToolStep{
		{command: `printf %s yolo-output`},
		{chunks: []string{"done"}},
	}}
	events := newYoloEvents()
	svc := newChatService(stream, events.emit)
	svc.SetYOLO(true)

	if err := svc.Ask("Print the yolo marker"); err != nil {
		t.Fatalf("Ask = %v, want no error", err)
	}
	if len(stream.requests) != 2 {
		t.Fatalf("provider requests = %d, want 2", len(stream.requests))
	}
	if got := toolResultContent(t, stream.requests[1]); got != "yolo-output" {
		t.Fatalf("tool result = %q, want yolo-output", got)
	}
	if req := events.lastRequest(); !req.YOLO {
		t.Fatalf("shell request yolo = %v, want true", req.YOLO)
	}
	if res := events.lastResult(); !res.Approved || !res.YOLO || res.Output != "yolo-output" {
		t.Fatalf("shell result = %#v, want approved YOLO with output", res)
	}
	_, turns := svc.CurrentSession()
	if len(turns) != 1 || len(turns[0].Traces) != 1 {
		t.Fatalf("Turns = %#v, want one Turn with one Tool trace", turns)
	}
	if trace := turns[0].Traces[0]; !trace.Approved || !trace.YOLO {
		t.Fatalf("Tool trace = %#v, want approved by YOLO mode", trace)
	}
}

func TestYOLOModeIsOffOnLaunchAndReportsState(t *testing.T) {
	svc := newChatService(&fakeModelStream{}, nil)
	if svc.YOLO() {
		t.Fatal("YOLO mode is on at launch")
	}
	svc.SetYOLO(true)
	if !svc.YOLO() {
		t.Fatal("YOLO() = false after SetYOLO(true)")
	}
	svc.SetYOLO(false)
	if svc.YOLO() {
		t.Fatal("YOLO() = true after SetYOLO(false)")
	}
}

func TestCheckingYOLOApprovesPendingRequest(t *testing.T) {
	marker := filepath.Join(t.TempDir(), "ran")
	stream := &fakeToolStream{steps: []fakeToolStep{
		{command: "touch " + marker},
		{chunks: []string{"done"}},
	}}
	events := newYoloEvents()
	svc := newChatService(stream, events.emit)

	done := startAsk(svc, "Please make a marker")
	waitUntil(t, func() bool { return events.requestCount() == 1 })
	if events.lastRequest().YOLO {
		t.Fatal("shell request was already YOLO before enabling YOLO mode")
	}
	if _, err := os.Stat(marker); err == nil {
		t.Fatal("command ran before YOLO mode was enabled")
	}

	svc.SetYOLO(true)
	waitForAsk(t, done)

	if _, err := os.Stat(marker); err != nil {
		t.Fatalf("command did not run after enabling YOLO mode: %v", err)
	}
	_, turns := svc.CurrentSession()
	if len(turns) != 1 || len(turns[0].Traces) != 1 {
		t.Fatalf("Turns = %#v, want one Turn with one Tool trace", turns)
	}
	if trace := turns[0].Traces[0]; !trace.Approved || !trace.YOLO {
		t.Fatalf("Tool trace = %#v, want approved by YOLO mode", trace)
	}
}

func TestUncheckingYOLOGatesLaterRequests(t *testing.T) {
	dir := t.TempDir()
	first := filepath.Join(dir, "first")
	second := filepath.Join(dir, "second")
	stream := &fakeToolStream{steps: []fakeToolStep{
		{command: "touch " + first},
		{command: "touch " + second},
		{chunks: []string{"done"}},
	}}
	events := newYoloEvents()
	svc := newChatService(stream, events.emit)
	stream.steps[1].before = func() { svc.SetYOLO(false) }
	svc.SetYOLO(true)

	done := startAsk(svc, "Make two markers")
	waitUntil(t, func() bool { return events.requestCount() == 2 })
	if events.lastRequest().YOLO {
		t.Fatal("second shell request was YOLO after unchecking YOLO mode")
	}
	if _, err := os.Stat(second); err == nil {
		t.Fatal("second command ran without a decision after unchecking YOLO mode")
	}
	svc.Approve()
	waitForAsk(t, done)

	if _, err := os.Stat(second); err != nil {
		t.Fatalf("second command did not run after Approve: %v", err)
	}
	results := func() []shellResultEvent {
		events.mu.Lock()
		defer events.mu.Unlock()
		return append([]shellResultEvent(nil), events.results...)
	}()
	if len(results) != 2 {
		t.Fatalf("shell results = %#v, want two", results)
	}
	if !results[0].YOLO || results[1].YOLO || !results[1].Approved {
		t.Fatalf("shell results = %#v, want first YOLO and second approved by hand", results)
	}
}

func TestCancelStopsCommandRunningUnderYOLO(t *testing.T) {
	dir := t.TempDir()
	started := filepath.Join(dir, "started")
	finished := filepath.Join(dir, "finished")
	command := "touch " + started + " && sleep 5 && touch " + finished
	stream := &fakeToolStream{steps: []fakeToolStep{
		{command: command},
		{chunks: []string{"should not answer"}},
	}}
	events := newYoloEvents()
	svc := newChatService(stream, events.emit)
	svc.SetYOLO(true)

	done := startAsk(svc, "Run a long command")
	waitForFile(t, started)
	svc.Cancel()
	waitForAsk(t, done)

	if _, err := os.Stat(finished); err == nil {
		t.Fatal("canceled command kept running")
	}
	if len(stream.requests) != 1 {
		t.Fatalf("provider requests = %d, want 1", len(stream.requests))
	}
	if res := events.lastResult(); res.Approved {
		t.Fatalf("shell result = %#v, canceled command should not settle", res)
	}
}

func TestYOLOToolTraceIsPersistedWithSession(t *testing.T) {
	store := t.TempDir()
	workspace := t.TempDir()
	stream := &fakeToolStream{steps: []fakeToolStep{
		{command: `printf %s yolo-trace`},
		{chunks: []string{"done"}},
	}}
	svc := newChatService(stream, nil)
	svc.useSessionStore(store, workspace)
	svc.SetYOLO(true)

	if err := svc.Ask("Run a YOLO command"); err != nil {
		t.Fatalf("Ask = %v, want no error", err)
	}

	reopened := newChatService(&fakeModelStream{chunks: []string{"unused"}}, nil)
	reopened.useSessionStore(store, workspace)
	_, turns := reopened.CurrentSession()
	if len(turns) != 1 || len(turns[0].Traces) != 1 {
		t.Fatalf("resumed Turns = %#v, want one Turn with one Tool trace", turns)
	}
	trace := turns[0].Traces[0]
	if trace.Command != `printf %s yolo-trace` || !trace.Approved || !trace.YOLO {
		t.Fatalf("resumed Tool trace = %#v, want approved by YOLO mode", trace)
	}
	if reopened.YOLO() {
		t.Fatal("YOLO mode survived relaunch")
	}
}
