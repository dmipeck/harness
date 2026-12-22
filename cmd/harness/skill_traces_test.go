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
