package main

import (
	"os"
	"path/filepath"
	"testing"
)

func writeInstructionFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("MkdirAll: %v", err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}
}

func isolatedInstructionEnv(t *testing.T) (home, workspace string) {
	t.Helper()
	home = t.TempDir()
	workspace = t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Setenv("AGENTS_DEPTH", "")
	return home, workspace
}

func newInstructionChatService(t *testing.T, workspace string) (*ChatService, *fakeModelStream) {
	t.Helper()
	stream := &fakeModelStream{chunks: []string{"ok"}}
	svc := newChatService(stream, nil)
	svc.useSessionStore(t.TempDir(), workspace)
	return svc, stream
}

func TestAskIncludesWorkspaceAgentsAsSystemMessage(t *testing.T) {
	_, workspace := isolatedInstructionEnv(t)
	agentsPath := filepath.Join(workspace, "AGENTS.md")
	writeInstructionFile(t, agentsPath, "Project rules apply.")

	svc, stream := newInstructionChatService(t, workspace)
	if err := svc.Ask("hello"); err != nil {
		t.Fatalf("Ask: %v", err)
	}
	if len(stream.requests) != 1 {
		t.Fatalf("provider requests = %d, want 1", len(stream.requests))
	}
	messages := stream.requests[0]
	if len(messages) != 2 {
		t.Fatalf("provider messages = %#v, want system and user", messages)
	}
	want := "## " + agentsPath + "\n\nProject rules apply."
	if messages[0].Role != "system" || messages[0].Content != want {
		t.Fatalf("system message = %#v, want %s %q", messages[0], "system", want)
	}
	if messages[1].Role != "user" || messages[1].Content != "hello" {
		t.Fatalf("user message = %#v, want user hello", messages[1])
	}
}
