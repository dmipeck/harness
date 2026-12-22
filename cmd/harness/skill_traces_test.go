package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSkillToolActivationRecordsPersistsAndViewsSkillTrace(t *testing.T) {
	store := t.TempDir()
	_, workspace := isolatedInstructionEnv(t)
	root := t.TempDir()
	writeSkill(t, filepath.Join(root, "review"), "---\nname: review\ndescription: Review changes\n---\n# Review\nSecret review body.")

	stream := &fakeToolStream{steps: []fakeToolStep{
		{skill: "review"},
		{chunks: []string{"reviewed"}},
	}}
	svc := newChatService(stream, nil)
	svc.skillRoots = func(string) []string { return []string{root} }
	svc.useSessionStore(store, workspace)
	if err := svc.Ask("please review this"); err != nil {
		t.Fatalf("Ask: %v", err)
	}

	turns := svc.liveTranscript()
	if len(turns) != 1 || len(turns[0].Traces) != 1 {
		t.Fatalf("Turn traces = %#v, want one skill trace", turns)
	}
	trace := turns[0].Traces[0]
	if trace.Kind != traceKindSkill || trace.Skill != "review" || trace.Command != "" {
		t.Fatalf("trace = %#v, want skill trace for review", trace)
	}

	_, views := svc.CurrentSession()
	if len(views) != 1 || len(views[0].Traces) != 1 {
		t.Fatalf("Session views = %#v, want one trace", views)
	}
	viewTrace := views[0].Traces[0]
	if viewTrace.Kind != traceKindSkill || viewTrace.Skill != "review" || viewTrace.Command != "" {
		t.Fatalf("view trace = %#v, want skill trace for review", viewTrace)
	}

	raw, err := os.ReadFile(sessionPath(store, workspace, svc.sessions[svc.sessionID].ID))
	if err != nil {
		t.Fatalf("ReadFile: %v", err)
	}
	jsonl := string(raw)
	if !strings.Contains(jsonl, `"kind":"skill"`) || !strings.Contains(jsonl, `"skill":"review"`) {
		t.Fatalf("session JSONL = %s, want skill kind and name", jsonl)
	}
	if strings.Contains(jsonl, "Secret review body.") {
		t.Fatalf("session JSONL = %s, must not persist the Skill body", jsonl)
	}
}

func writeOldShellSession(t *testing.T, store, workspace, id string) {
	t.Helper()
	path := sessionPath(store, workspace, id)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("MkdirAll: %v", err)
	}
	content := `{"v":1,"kind":"session","id":"old-shell","title":"Run a command","updated_at":"2025-01-02T03:04:05Z"}
{"v":1,"kind":"turn","question":"Run a command","answer":"first answer","traces":[{"ID":"call_shell","Command":"printf %s old","Approved":true,"Output":"old"}]}
`
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}
}

func TestOldShellTraceJSONLLoadsReplaysAndViews(t *testing.T) {
	store := t.TempDir()
	workspace := t.TempDir()
	writeOldShellSession(t, store, workspace, "old-shell")

	later := &fakeModelStream{chunks: []string{"second answer"}}
	svc := newChatService(later, nil)
	svc.useSessionStore(store, workspace)

	info, views := svc.CurrentSession()
	if info.ID != "old-shell" {
		t.Fatalf("resumed id = %q, want old-shell", info.ID)
	}
	if len(views) != 1 || len(views[0].Traces) != 1 {
		t.Fatalf("resumed views = %#v, want one shell trace", views)
	}
	trace := views[0].Traces[0]
	if trace.Kind != traceKindShell || trace.Command != "printf %s old" || !trace.Approved || trace.Output != "old" {
		t.Fatalf("view trace = %#v, want old shell trace", trace)
	}

	if err := svc.Ask("What did that print?"); err != nil {
		t.Fatalf("Ask after resume: %v", err)
	}
	if len(later.requests) != 1 {
		t.Fatalf("provider requests = %d, want 1", len(later.requests))
	}
	assertToolTraceTurn(t, later.requests[0], "Run a command", []toolTraceWant{{
		callID: "call_shell", command: "printf %s old", result: "old",
	}}, "first answer", "What did that print?")
}
