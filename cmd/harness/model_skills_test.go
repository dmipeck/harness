package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func firstUserContent(messages []chatMessage) string {
	for _, message := range messages {
		if message.Role == "user" {
			return message.Content
		}
	}
	return ""
}

func TestAskSystemPromptPlacesSkillCatalogAfterInstructions(t *testing.T) {
	home, workspace := isolatedInstructionEnv(t)
	t.Setenv("HOME", home)
	agentsPath := filepath.Join(workspace, "AGENTS.md")
	writeInstructionFile(t, agentsPath, "Project rules.")

	root := t.TempDir()
	writeSkill(t, filepath.Join(root, "zeta"), "---\nname: zeta\ndescription: Last skill\n---\nZeta body")
	writeSkill(t, filepath.Join(root, "alpha"), "---\nname: alpha\ndescription: First skill\n---\nAlpha body")
	writeSkill(t, filepath.Join(root, "manual"), "---\nname: manual\ndescription: Only by user\ndisable-model-invocation: true\n---\nManual body")

	stream := &fakeModelStream{chunks: []string{"ok"}}
	svc := newChatService(stream, nil)
	svc.skillRoots = func(string) []string { return []string{root} }
	svc.useSessionStore(t.TempDir(), workspace)
	if err := svc.Ask("hello"); err != nil {
		t.Fatalf("Ask: %v", err)
	}

	content := stream.requests[0][0].Content
	instructions := "## " + agentsPath + "\n\nProject rules."
	if !strings.HasPrefix(content, instructions) {
		t.Fatalf("system message = %q, want instruction tiers first", content)
	}
	catalog := strings.TrimPrefix(content, instructions)
	if !strings.Contains(catalog, "`skill` Tool") {
		t.Fatalf("catalog = %q, want activation instructions mentioning the skill Tool", catalog)
	}
	alpha := strings.Index(catalog, "alpha")
	zeta := strings.Index(catalog, "zeta")
	if alpha < 0 || zeta < 0 {
		t.Fatalf("catalog = %q, want alpha and zeta", catalog)
	}
	if alpha > zeta {
		t.Fatalf("catalog = %q, want Skills sorted alphabetically", catalog)
	}
	if !strings.Contains(catalog, "First skill") || !strings.Contains(catalog, "Last skill") {
		t.Fatalf("catalog = %q, want Skill descriptions", catalog)
	}
	if strings.Contains(catalog, "manual") || strings.Contains(catalog, "Only by user") {
		t.Fatalf("catalog = %q, must exclude model-disabled Skills", catalog)
	}
}

func TestAskOmitsSkillCatalogWhenOnlyModelDisabledSkillsExist(t *testing.T) {
	_, workspace := isolatedInstructionEnv(t)
	root := t.TempDir()
	writeSkill(t, filepath.Join(root, "manual"), "---\nname: manual\ndescription: Only by user\ndisable-model-invocation: true\n---\nManual body")

	stream := &fakeModelStream{chunks: []string{"ok"}}
	svc := newChatService(stream, nil)
	svc.skillRoots = func(string) []string { return []string{root} }
	svc.useSessionStore(t.TempDir(), workspace)
	if err := svc.Ask("hello"); err != nil {
		t.Fatalf("Ask: %v", err)
	}
	messages := stream.requests[0]
	if len(messages) != 1 || messages[0].Role != "user" || messages[0].Content != "hello" {
		t.Fatalf("provider messages = %#v, want only the user message", messages)
	}
}

func newSkillToolChatService(t *testing.T, root string, stream modelStream, emit func(string, any)) *ChatService {
	t.Helper()
	_, workspace := isolatedInstructionEnv(t)
	svc := newChatService(stream, emit)
	svc.skillRoots = func(string) []string { return []string{root} }
	svc.useSessionStore(t.TempDir(), workspace)
	return svc
}

func TestSkillToolLoadsBodyAndBaseDirectoryFreshAndContinues(t *testing.T) {
	root := t.TempDir()
	reviewDir := filepath.Join(root, "review")
	writeSkill(t, reviewDir, "---\nname: review\ndescription: Review changes\n---\n# Review\nOld body.")

	var events []string
	stream := &fakeToolStream{steps: []fakeToolStep{
		{skill: "review", before: func() {
			writeSkill(t, reviewDir, "---\nname: review\ndescription: Review changes\n---\n# Review\nNew body.")
		}},
		{chunks: []string{"reviewed"}},
	}}
	svc := newSkillToolChatService(t, root, stream, func(name string, _ any) {
		events = append(events, name)
	})
	if err := svc.Ask("please review this"); err != nil {
		t.Fatalf("Ask: %v", err)
	}
	if len(stream.requests) != 2 {
		t.Fatalf("provider requests = %d, want 2", len(stream.requests))
	}
	for _, event := range events {
		if event == eventShellRequest {
			t.Fatal("skill activation emitted a shell approval request")
		}
	}
	result := toolResultContent(t, stream.requests[1])
	if !strings.Contains(result, "New body.") || strings.Contains(result, "Old body.") {
		t.Fatalf("skill tool result = %q, want freshly read body", result)
	}
	if !strings.Contains(result, reviewDir) {
		t.Fatalf("skill tool result = %q, want base directory %q", result, reviewDir)
	}
	followUp := stream.requests[1]
	lastTool := followUp[len(followUp)-1]
	if lastTool.Role != "tool" || lastTool.ToolCallID != "call_skill" {
		t.Fatalf("follow-up tool message = %#v, want tool result for call_skill", lastTool)
	}
	var call *toolCall
	for i := range followUp {
		if len(followUp[i].ToolCalls) > 0 {
			call = &followUp[i].ToolCalls[0]
		}
	}
	if call == nil || call.ID != "call_skill" || call.Name != skillToolName || call.Skill != "review" {
		t.Fatalf("follow-up tool call = %#v, want skill review", call)
	}
	if turns := svc.liveTranscript(); len(turns) != 1 || turns[0].Answer != "reviewed" {
		t.Fatalf("transcript = %#v, want continued answer", turns)
	}
}

func TestSkillToolErrorsContinueTurn(t *testing.T) {
	cases := []struct {
		name     string
		request  string
		wantText string
		setup    func(t *testing.T, root string) func()
	}{
		{
			name:     "unknown",
			request:  "missing",
			wantText: "unknown",
			setup: func(t *testing.T, root string) func() {
				writeSkill(t, filepath.Join(root, "review"), "---\nname: review\ndescription: Review changes\n---\nBody")
				return nil
			},
		},
		{
			name:     "model disabled",
			request:  "manual",
			wantText: "cannot be invoked by the model",
			setup: func(t *testing.T, root string) func() {
				writeSkill(t, filepath.Join(root, "manual"), "---\nname: manual\ndescription: Manual only\ndisable-model-invocation: true\n---\nManual body")
				return nil
			},
		},
		{
			name:     "unavailable",
			request:  "vanish",
			wantText: "unavailable",
			setup: func(t *testing.T, root string) func() {
				skillPath := writeSkill(t, filepath.Join(root, "vanish"), "---\nname: vanish\ndescription: Disappears\n---\nVanish body")
				return func() { _ = os.Remove(skillPath) }
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			before := tc.setup(t, root)
			var events []string
			stream := &fakeToolStream{steps: []fakeToolStep{
				{skill: tc.request, before: before},
				{chunks: []string{"recovered"}},
			}}
			svc := newSkillToolChatService(t, root, stream, func(name string, _ any) {
				events = append(events, name)
			})
			if err := svc.Ask("use the skill"); err != nil {
				t.Fatalf("Ask: %v", err)
			}
			if len(stream.requests) != 2 {
				t.Fatalf("provider requests = %d, want Turn to continue with 2 requests", len(stream.requests))
			}
			for _, event := range events {
				if event == eventShellRequest {
					t.Fatal("skill error emitted a shell approval request")
				}
			}
			result := toolResultContent(t, stream.requests[1])
			if !strings.HasPrefix(result, "Error:") || !strings.Contains(result, tc.wantText) || !strings.Contains(result, tc.request) {
				t.Fatalf("skill tool error = %q, want Error mentioning %q and %q", result, tc.request, tc.wantText)
			}
			if turns := svc.liveTranscript(); len(turns) != 1 || turns[0].Answer != "recovered" {
				t.Fatalf("transcript = %#v, want Turn to continue to recovered", turns)
			}
		})
	}
}

func TestSkillToolIgnoresAllowedToolsAndDoesNotLoadReferences(t *testing.T) {
	root := t.TempDir()
	reviewDir := filepath.Join(root, "review")
	writeSkill(t, reviewDir, "---\nname: review\ndescription: Review changes\nallowed-tools: shell\n---\n# Review\nUse references if needed.")
	writeInstructionFile(t, filepath.Join(reviewDir, "references", "secret.txt"), "REFERENCE_SECRET")

	stream := &fakeToolStream{steps: []fakeToolStep{
		{skill: "review"},
		{command: `printf %s shell-ran`},
		{chunks: []string{"done"}},
	}}
	pending := make(chan struct{}, 1)
	svc := newSkillToolChatService(t, root, stream, func(name string, _ any) {
		if name == eventShellRequest {
			pending <- struct{}{}
		}
	})
	done := startAsk(svc, "use review then run a command")
	waitForShellRequest(t, pending)

	if len(stream.requests) < 2 {
		t.Fatalf("provider requests = %d, want skill activation followed by shell call", len(stream.requests))
	}
	result := toolResultContent(t, stream.requests[1])
	if !strings.Contains(result, "# Review\nUse references if needed.") {
		t.Fatalf("skill tool result = %q, want Skill body", result)
	}
	if strings.Contains(result, "REFERENCE_SECRET") || strings.Contains(result, "allowed-tools") {
		t.Fatalf("skill tool result = %q, must not load references or expose allowed-tools", result)
	}
	svc.Approve()
	waitForAsk(t, done)
	if len(stream.requests) != 3 {
		t.Fatalf("provider requests = %d, want 3", len(stream.requests))
	}
}

func TestOpenAISkillToolCallAutoApprovesAndContinues(t *testing.T) {
	_, workspace := isolatedInstructionEnv(t)
	root := t.TempDir()
	reviewDir := filepath.Join(root, "review")
	writeSkill(t, reviewDir, "---\nname: review\ndescription: Review changes\n---\n# Review\nCheck everything.")

	var requests []openAIChatRequest
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		req := decodeOpenAIChatRequest(t, r)
		requests = append(requests, req)
		if len(requests) == 1 {
			writeOpenAIToolCallNameSSE(w, "call_skill", skillToolName, `{"na`, `me":"review"}`)
			return
		}
		writeOpenAISSE(w, "used skill")
	}))
	t.Cleanup(server.Close)

	svc := newChatService(newOpenAIStream(server.URL+"/v1", "test-model", "test-key"), func(name string, _ any) {
		if name == eventShellRequest {
			t.Errorf("skill activation emitted shell approval request")
		}
	})
	svc.skillRoots = func(string) []string { return []string{root} }
	svc.useSessionStore(t.TempDir(), workspace)
	if err := svc.Ask("review this"); err != nil {
		t.Fatalf("Ask: %v", err)
	}
	if len(requests) != 2 {
		t.Fatalf("provider requests = %d, want 2", len(requests))
	}

	var toolCall openAIToolCallMsg
	foundCall := false
	for _, message := range requests[1].Messages {
		if len(message.ToolCalls) > 0 {
			toolCall = message.ToolCalls[0]
			foundCall = true
		}
	}
	if !foundCall {
		t.Fatalf("follow-up messages = %#v, want assistant skill tool call", requests[1].Messages)
	}
	if toolCall.ID != "call_skill" || toolCall.Function.Name != skillToolName {
		t.Fatalf("tool call = %#v, want call_skill %s", toolCall, skillToolName)
	}
	var args struct {
		Name string `json:"name"`
	}
	if err := json.Unmarshal([]byte(toolCall.Function.Arguments), &args); err != nil {
		t.Fatalf("decode skill arguments: %v", err)
	}
	if args.Name != "review" {
		t.Fatalf("skill arguments = %q, want review", toolCall.Function.Arguments)
	}
	result := openAIToolResult(t, requests[1].Messages)
	if !strings.Contains(result, "# Review\nCheck everything.") {
		t.Fatalf("skill tool result = %q, want Skill body", result)
	}
	if !strings.Contains(result, reviewDir) {
		t.Fatalf("skill tool result = %q, want base directory %q", result, reviewDir)
	}
	if turns := svc.liveTranscript(); len(turns) != 1 || turns[0].Answer != "used skill" {
		t.Fatalf("transcript = %#v, want continued answer", turns)
	}
}

func TestAskIncludesSkillCatalogWithoutInstructionTiers(t *testing.T) {
	_, workspace := isolatedInstructionEnv(t)
	root := t.TempDir()
	writeSkill(t, filepath.Join(root, "review"), "---\nname: review\ndescription: Review changes\n---\nReview body")

	stream := &fakeModelStream{chunks: []string{"ok"}}
	svc := newChatService(stream, nil)
	svc.skillRoots = func(string) []string { return []string{root} }
	svc.useSessionStore(t.TempDir(), workspace)
	if err := svc.Ask("hello"); err != nil {
		t.Fatalf("Ask: %v", err)
	}
	messages := stream.requests[0]
	if len(messages) != 2 || messages[0].Role != "system" || messages[1].Role != "user" {
		t.Fatalf("provider messages = %#v, want system catalog then user", messages)
	}
	if !strings.Contains(messages[0].Content, "review") || !strings.Contains(messages[0].Content, "Review changes") {
		t.Fatalf("system message = %q, want review catalog entry", messages[0].Content)
	}
}
