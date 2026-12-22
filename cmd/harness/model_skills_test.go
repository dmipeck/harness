package main

import (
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
