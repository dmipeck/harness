package main

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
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

func TestAskOrdersInstructionTiersWithPathHeadings(t *testing.T) {
	home := t.TempDir()
	parent := t.TempDir()
	workspace := filepath.Join(parent, "project")
	if err := os.MkdirAll(workspace, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Setenv("AGENTS_DEPTH", "")

	globalPath := filepath.Join(home, ".agents", "AGENTS.md")
	llmsPath := filepath.Join(workspace, "llms.txt")
	localAgentsPath := filepath.Join(workspace, ".agents", "AGENTS.md")
	rootAgentsPath := filepath.Join(workspace, "AGENTS.md")
	writeInstructionFile(t, globalPath, "Global rules.")
	writeInstructionFile(t, llmsPath, "PRD text.")
	writeInstructionFile(t, localAgentsPath, "Workspace agents rules.")
	writeInstructionFile(t, rootAgentsPath, "Root project rules.")
	writeInstructionFile(t, filepath.Join(parent, "AGENTS.md"), "Parent rules.")
	writeInstructionFile(t, filepath.Join(workspace, "pkg", "AGENTS.md"), "Subfolder rules.")

	svc, stream := newInstructionChatService(t, workspace)
	if err := svc.Ask("hello"); err != nil {
		t.Fatalf("Ask: %v", err)
	}
	content := stream.requests[0][0].Content
	want := strings.Join([]string{
		"## " + globalPath + "\n\nGlobal rules.",
		"## " + llmsPath + "\n\nPRD text.",
		"## " + localAgentsPath + "\n\nWorkspace agents rules.",
		"## " + rootAgentsPath + "\n\nRoot project rules.",
	}, "\n\n")
	if content != want {
		t.Fatalf("system message = %q, want %q", content, want)
	}
	if strings.Contains(content, "Parent rules.") || strings.Contains(content, "Subfolder rules.") {
		t.Fatalf("system message = %q, must ignore parent and subfolder AGENTS.md", content)
	}
}

func TestAskHonorsAgentsDepth(t *testing.T) {
	for _, tc := range []struct {
		name  string
		depth string
		want  []string
	}{
		{name: "default", depth: "", want: []string{"global", "llms", "local", "root"}},
		{name: "one", depth: "1", want: []string{"global"}},
		{name: "two", depth: "2", want: []string{"global", "llms", "local"}},
		{name: "three", depth: "3", want: []string{"global", "llms", "local", "root"}},
		{name: "four", depth: "4", want: []string{"global", "llms", "local", "root"}},
		{name: "invalid falls back to default", depth: "many", want: []string{"global", "llms", "local", "root"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			home, workspace := isolatedInstructionEnv(t)
			t.Setenv("AGENTS_DEPTH", tc.depth)
			paths := map[string]string{
				"global": filepath.Join(home, ".agents", "AGENTS.md"),
				"llms":   filepath.Join(workspace, "llms.txt"),
				"local":  filepath.Join(workspace, ".agents", "AGENTS.md"),
				"root":   filepath.Join(workspace, "AGENTS.md"),
			}
			for label, path := range paths {
				writeInstructionFile(t, path, label+" rules")
			}

			svc, stream := newInstructionChatService(t, workspace)
			if err := svc.Ask("hello"); err != nil {
				t.Fatalf("Ask: %v", err)
			}
			sections := make([]string, 0, len(tc.want))
			for _, label := range tc.want {
				sections = append(sections, "## "+paths[label]+"\n\n"+label+" rules")
			}
			want := strings.Join(sections, "\n\n")
			if got := stream.requests[0][0].Content; got != want {
				t.Fatalf("system message = %q, want %q", got, want)
			}
		})
	}
}

func TestAskOmitsSystemMessageWhenNoInstructionTierExists(t *testing.T) {
	_, workspace := isolatedInstructionEnv(t)
	svc, stream := newInstructionChatService(t, workspace)
	if err := svc.Ask("hello"); err != nil {
		t.Fatalf("Ask: %v", err)
	}
	messages := stream.requests[0]
	if len(messages) != 1 || messages[0].Role != "user" || messages[0].Content != "hello" {
		t.Fatalf("provider messages = %#v, want only the user message", messages)
	}
}

func TestAskIncludesOnlyPresentInstructionTiers(t *testing.T) {
	_, workspace := isolatedInstructionEnv(t)
	localAgentsPath := filepath.Join(workspace, ".agents", "AGENTS.md")
	writeInstructionFile(t, localAgentsPath, "Workspace agents rules.")

	svc, stream := newInstructionChatService(t, workspace)
	if err := svc.Ask("hello"); err != nil {
		t.Fatalf("Ask: %v", err)
	}
	want := "## " + localAgentsPath + "\n\nWorkspace agents rules."
	if got := stream.requests[0][0].Content; got != want {
		t.Fatalf("system message = %q, want %q", got, want)
	}
}

func TestAskReadsInstructionTiersFreshOnEveryTurn(t *testing.T) {
	_, workspace := isolatedInstructionEnv(t)
	agentsPath := filepath.Join(workspace, "AGENTS.md")
	writeInstructionFile(t, agentsPath, "First version.")

	svc, stream := newInstructionChatService(t, workspace)
	if err := svc.Ask("first"); err != nil {
		t.Fatalf("first Ask: %v", err)
	}
	if got := stream.requests[0][0].Content; !strings.Contains(got, "First version.") {
		t.Fatalf("first system message = %q, want First version.", got)
	}

	writeInstructionFile(t, agentsPath, "Second version.")
	if err := svc.Ask("second"); err != nil {
		t.Fatalf("second Ask: %v", err)
	}
	if got := stream.requests[1][0].Content; !strings.Contains(got, "Second version.") || strings.Contains(got, "First version.") {
		t.Fatalf("second system message = %q, want only Second version.", got)
	}
}

func TestAskUsesInstructionTiersOfSwitchedWorkspace(t *testing.T) {
	home, firstWorkspace := isolatedInstructionEnv(t)
	secondWorkspace := t.TempDir()
	t.Setenv("HOME", home)
	writeInstructionFile(t, filepath.Join(firstWorkspace, "AGENTS.md"), "First workspace rules.")
	writeInstructionFile(t, filepath.Join(secondWorkspace, "AGENTS.md"), "Second workspace rules.")

	svc, stream := newInstructionChatService(t, firstWorkspace)
	if err := svc.Ask("first"); err != nil {
		t.Fatalf("first Ask: %v", err)
	}
	if _, _, err := svc.SetWorkspace(secondWorkspace); err != nil {
		t.Fatalf("SetWorkspace: %v", err)
	}
	if err := svc.Ask("second"); err != nil {
		t.Fatalf("second Ask: %v", err)
	}
	got := stream.requests[1][0].Content
	if !strings.Contains(got, "Second workspace rules.") || strings.Contains(got, "First workspace rules.") {
		t.Fatalf("switched system message = %q, want only Second workspace rules.", got)
	}
}

func TestAskNeverPersistsInstructionTierContent(t *testing.T) {
	home, workspace := isolatedInstructionEnv(t)
	t.Setenv("HOME", home)
	store := t.TempDir()
	writeInstructionFile(t, filepath.Join(home, ".agents", "AGENTS.md"), "GLOBAL_SECRET_INSTRUCTION")
	writeInstructionFile(t, filepath.Join(workspace, "AGENTS.md"), "WORKSPACE_SECRET_INSTRUCTION")

	stream := &fakeModelStream{chunks: []string{"ok"}}
	svc := newChatService(stream, nil)
	svc.useSessionStore(store, workspace)
	if err := svc.Ask("hello"); err != nil {
		t.Fatalf("Ask: %v", err)
	}
	info, _ := svc.CurrentSession()
	raw, err := os.ReadFile(sessionPath(store, workspace, info.ID))
	if err != nil {
		t.Fatalf("ReadFile: %v", err)
	}
	if strings.Contains(string(raw), "SECRET_INSTRUCTION") {
		t.Fatalf("session JSONL = %s, must not persist instruction tiers", raw)
	}
}

func TestAskKeepsSystemMessageOnToolContinuation(t *testing.T) {
	_, workspace := isolatedInstructionEnv(t)
	agentsPath := filepath.Join(workspace, "AGENTS.md")
	writeInstructionFile(t, agentsPath, "Project rules.")

	stream := approveAndFinish(`printf %s hi`)
	pending := make(chan struct{}, 1)
	svc := newChatService(stream, func(name string, _ any) {
		if name == eventShellRequest {
			pending <- struct{}{}
		}
	})
	svc.useSessionStore(t.TempDir(), workspace)
	done := startAsk(svc, "run it")
	waitForShellRequest(t, pending)
	svc.Approve()
	waitForAsk(t, done)

	want := "## " + agentsPath + "\n\nProject rules."
	if len(stream.requests) != 2 {
		t.Fatalf("provider requests = %d, want 2", len(stream.requests))
	}
	for i, request := range stream.requests {
		if len(request) == 0 || request[0].Role != "system" || request[0].Content != want {
			t.Fatalf("request %d first message = %#v, want system %q", i, request, want)
		}
	}
}

func TestOpenAIRequestCarriesInstructionSystemMessage(t *testing.T) {
	_, workspace := isolatedInstructionEnv(t)
	agentsPath := filepath.Join(workspace, "AGENTS.md")
	writeInstructionFile(t, agentsPath, "Project rules.")

	var got openAIChatRequest
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = decodeOpenAIChatRequest(t, r)
		writeOpenAISSE(w, "ok")
	}))
	t.Cleanup(server.Close)

	svc := newChatService(newOpenAIStream(server.URL+"/v1", "test-model", "test-key"), nil)
	svc.useSessionStore(t.TempDir(), workspace)
	if err := svc.Ask("hello"); err != nil {
		t.Fatalf("Ask: %v", err)
	}
	want := "## " + agentsPath + "\n\nProject rules."
	if len(got.Messages) == 0 || got.Messages[0].Role != "system" || got.Messages[0].Content != want {
		t.Fatalf("OpenAI messages = %#v, want leading system %q", got.Messages, want)
	}
}

func TestAskUsesDefaultWorkspaceForInstructionTiers(t *testing.T) {
	home := t.TempDir()
	workspace := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Setenv("AGENTS_DEPTH", "")
	t.Chdir(workspace)
	cwd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	agentsPath := filepath.Join(cwd, "AGENTS.md")
	writeInstructionFile(t, agentsPath, "Default workspace rules.")

	stream := &fakeModelStream{chunks: []string{"ok"}}
	svc := newChatService(stream, nil)
	svc.skillRoots = func(string) []string { return nil }
	if err := svc.Ask("hello"); err != nil {
		t.Fatalf("Ask: %v", err)
	}
	if len(stream.requests[0]) == 0 || stream.requests[0][0].Role != "system" {
		t.Fatalf("provider messages = %#v, want leading system instruction tier", stream.requests[0])
	}
	want := "## " + agentsPath + "\n\nDefault workspace rules."
	if got := stream.requests[0][0].Content; got != want {
		t.Fatalf("system message = %q, want %q", got, want)
	}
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
