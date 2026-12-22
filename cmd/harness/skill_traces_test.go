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

func TestSkillToolActivationEmitsLiveTraceEvent(t *testing.T) {
	root := t.TempDir()
	writeSkill(t, filepath.Join(root, "review"), "---\nname: review\ndescription: Review changes\n---\n# Review\nBody.")

	stream := &fakeToolStream{steps: []fakeToolStep{
		{skill: "review"},
		{chunks: []string{"reviewed"}},
	}}
	var got []skillTraceEvent
	svc := newSkillToolChatService(t, root, stream, func(name string, data any) {
		if name != eventSkillTrace {
			return
		}
		ev, ok := data.(skillTraceEvent)
		if !ok {
			t.Fatalf("skill trace data = %T, want skillTraceEvent", data)
		}
		got = append(got, ev)
	})
	if err := svc.Ask("please review this"); err != nil {
		t.Fatalf("Ask: %v", err)
	}
	if len(got) != 1 {
		t.Fatalf("skill trace events = %#v, want one", got)
	}
	if got[0].Skill != "review" || got[0].SessionID == "" {
		t.Fatalf("skill trace event = %#v, want skill review with session id", got[0])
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

func stripSystemMessage(messages []chatMessage) []chatMessage {
	if len(messages) > 0 && messages[0].Role == "system" {
		return messages[1:]
	}
	return messages
}

func persistSkillActivation(t *testing.T, store, workspace, root string) {
	t.Helper()
	stream := &fakeToolStream{steps: []fakeToolStep{
		{skill: "review"},
		{chunks: []string{"first answer"}},
	}}
	svc := newChatService(stream, nil)
	svc.skillRoots = func(string) []string { return []string{root} }
	svc.useSessionStore(store, workspace)
	if err := svc.Ask("please review"); err != nil {
		t.Fatalf("first Ask: %v", err)
	}
}

func TestSkillTraceReplayReadsCurrentSkillFile(t *testing.T) {
	store := t.TempDir()
	_, workspace := isolatedInstructionEnv(t)
	root := t.TempDir()
	reviewDir := filepath.Join(root, "review")
	writeSkill(t, reviewDir, "---\nname: review\ndescription: Review changes\n---\n# Review\nOld body.")
	persistSkillActivation(t, store, workspace, root)

	writeSkill(t, reviewDir, "---\nname: review\ndescription: Review changes\n---\n# Review\nEdited body.")

	later := &fakeModelStream{chunks: []string{"second answer"}}
	reopened := newChatService(later, nil)
	reopened.skillRoots = func(string) []string { return []string{root} }
	reopened.useSessionStore(store, workspace)
	if err := reopened.Ask("follow up"); err != nil {
		t.Fatalf("Ask after resume: %v", err)
	}
	if len(later.requests) != 1 {
		t.Fatalf("provider requests = %d, want 1", len(later.requests))
	}
	messages := stripSystemMessage(later.requests[0])
	if len(messages) != 5 {
		t.Fatalf("provider messages = %#v, want 5", messages)
	}
	if messages[1].Role != "assistant" || len(messages[1].ToolCalls) != 1 {
		t.Fatalf("assistant tool call = %#v, want one skill call", messages[1])
	}
	call := messages[1].ToolCalls[0]
	if call.ID != "call_skill" || call.Name != skillToolName || call.Skill != "review" {
		t.Fatalf("tool call = %#v, want call_skill skill review", call)
	}
	result := messages[2]
	if result.Role != "tool" || result.ToolCallID != "call_skill" {
		t.Fatalf("tool result = %#v, want paired call_skill result", result)
	}
	if !strings.Contains(result.Content, "# Review\nEdited body.") || strings.Contains(result.Content, "Old body.") {
		t.Fatalf("replayed skill result = %q, want edited current body only", result.Content)
	}
	if !strings.Contains(result.Content, reviewDir) {
		t.Fatalf("replayed skill result = %q, want base directory %q", result.Content, reviewDir)
	}
}

func TestSkillTraceReplayReadsCurrentSkillEvenWhenModelDisabled(t *testing.T) {
	store := t.TempDir()
	_, workspace := isolatedInstructionEnv(t)
	root := t.TempDir()
	reviewDir := filepath.Join(root, "review")
	writeSkill(t, reviewDir, "---\nname: review\ndescription: Review changes\n---\n# Review\nOld body.")
	persistSkillActivation(t, store, workspace, root)

	writeSkill(t, reviewDir, "---\nname: review\ndescription: Review changes\ndisable-model-invocation: true\n---\n# Review\nEdited body.")

	later := &fakeModelStream{chunks: []string{"second answer"}}
	reopened := newChatService(later, nil)
	reopened.skillRoots = func(string) []string { return []string{root} }
	reopened.useSessionStore(store, workspace)
	if err := reopened.Ask("follow up"); err != nil {
		t.Fatalf("Ask after resume: %v", err)
	}
	messages := stripSystemMessage(later.requests[0])
	if len(messages) != 5 {
		t.Fatalf("provider messages = %#v, want 5", messages)
	}
	result := messages[2]
	if !strings.Contains(result.Content, "# Review\nEdited body.") || strings.Contains(result.Content, "cannot be invoked") {
		t.Fatalf("replayed skill result = %q, want current body despite model-invocation flag", result.Content)
	}
}

func TestSkillTraceReplayMissingOrInvalidFileReturnsUnavailablePairedResult(t *testing.T) {
	cases := []struct {
		name   string
		mutate func(t *testing.T, skillPath string)
	}{
		{
			name: "missing",
			mutate: func(t *testing.T, skillPath string) {
				if err := os.Remove(skillPath); err != nil {
					t.Fatalf("Remove: %v", err)
				}
			},
		},
		{
			name: "invalid",
			mutate: func(t *testing.T, skillPath string) {
				if err := os.WriteFile(skillPath, []byte("---\nname: review\n---\n# Review\nMissing description."), 0o644); err != nil {
					t.Fatalf("WriteFile: %v", err)
				}
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			store := t.TempDir()
			_, workspace := isolatedInstructionEnv(t)
			root := t.TempDir()
			skillPath := writeSkill(t, filepath.Join(root, "review"), "---\nname: review\ndescription: Review changes\n---\n# Review\nOld body.")
			persistSkillActivation(t, store, workspace, root)
			tc.mutate(t, skillPath)

			later := &fakeModelStream{chunks: []string{"second answer"}}
			reopened := newChatService(later, nil)
			reopened.skillRoots = func(string) []string { return []string{root} }
			reopened.useSessionStore(store, workspace)

			_, views := reopened.CurrentSession()
			if len(views) != 1 || len(views[0].Traces) != 1 || views[0].Traces[0].Kind != traceKindSkill || views[0].Traces[0].Skill != "review" {
				t.Fatalf("resumed views = %#v, want the skill trace", views)
			}
			if err := reopened.Ask("follow up"); err != nil {
				t.Fatalf("Ask after resume: %v", err)
			}
			if len(later.requests) != 1 {
				t.Fatalf("provider requests = %d, want 1", len(later.requests))
			}
			messages := stripSystemMessage(later.requests[0])
			if len(messages) != 5 {
				t.Fatalf("provider messages = %#v, want 5", messages)
			}
			if messages[1].Role != "assistant" || len(messages[1].ToolCalls) != 1 {
				t.Fatalf("assistant tool call = %#v, want one skill call", messages[1])
			}
			call := messages[1].ToolCalls[0]
			if call.ID != "call_skill" || call.Name != skillToolName || call.Skill != "review" {
				t.Fatalf("tool call = %#v, want call_skill skill review", call)
			}
			result := messages[2]
			if result.Role != "tool" || result.ToolCallID != "call_skill" {
				t.Fatalf("tool result = %#v, want paired call_skill result", result)
			}
			if !strings.HasPrefix(result.Content, "Error:") || !strings.Contains(result.Content, "unavailable") || !strings.Contains(result.Content, "review") {
				t.Fatalf("replayed unavailable result = %q, want Error mentioning unavailable review", result.Content)
			}
		})
	}
}
