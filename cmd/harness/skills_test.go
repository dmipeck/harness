package main

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func writeSkill(t *testing.T, dir, content string) string {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("MkdirAll: %v", err)
	}
	path := filepath.Join(dir, skillFileName)
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}
	return path
}

func captureStderr(t *testing.T, fn func()) string {
	t.Helper()
	f, err := os.CreateTemp(t.TempDir(), "stderr-*")
	if err != nil {
		t.Fatalf("CreateTemp: %v", err)
	}
	old := os.Stderr
	os.Stderr = f
	defer func() { os.Stderr = old }()
	fn()
	if err := f.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	os.Stderr = old
	data, err := os.ReadFile(f.Name())
	if err != nil {
		t.Fatalf("ReadFile: %v", err)
	}
	return string(data)
}

func TestDiscoverSkillsNestedAndKeyedByFrontmatterName(t *testing.T) {
	root := t.TempDir()
	writeSkill(t, filepath.Join(root, "dmipeck", "golang", "api"), "---\nname: golang-api\ndescription: OpenAPI Go codegen\n---\n# API\n")
	writeSkill(t, filepath.Join(root, "mattpocock", "review"), "---\nname: review\ndescription: Review changes\n---\n# Review\n")

	scan := discoverSkills([]string{root}, defaultSkillsMaxDepth)
	if len(scan.Skills) != 2 {
		t.Fatalf("Skills = %#v, want 2", scan.Skills)
	}
	if scan.Skills[0].Name != "golang-api" || scan.Skills[1].Name != "review" {
		t.Fatalf("Names = %q, %q", scan.Skills[0].Name, scan.Skills[1].Name)
	}
	if scan.Skills[0].Dir != filepath.Join(root, "dmipeck", "golang", "api") {
		t.Fatalf("Dir = %q", scan.Skills[0].Dir)
	}
	if scan.Skills[0].Body != "# API" {
		t.Fatalf("Body = %q", scan.Skills[0].Body)
	}
}

func TestDiscoverSkillsFollowsSymlinkedRoot(t *testing.T) {
	realRoot := t.TempDir()
	writeSkill(t, filepath.Join(realRoot, "mattpocock", "review"), "---\nname: review\ndescription: Review changes\n---\n# Review\n")

	linkRoot := filepath.Join(t.TempDir(), "skills")
	if err := os.Symlink(realRoot, linkRoot); err != nil {
		t.Skipf("symlink unavailable: %v", err)
	}

	scan := discoverSkills([]string{linkRoot}, defaultSkillsMaxDepth)
	if len(scan.Skills) != 1 || scan.Skills[0].Name != "review" {
		t.Fatalf("Skills = %#v, want [review]", scan.Skills)
	}
	if scan.Skills[0].Dir != filepath.Join(realRoot, "mattpocock", "review") {
		t.Fatalf("Dir = %q, want resolved target dir", scan.Skills[0].Dir)
	}
}

func TestDefaultSkillRootsPrecedenceAcrossWorkspaceConfigAndShared(t *testing.T) {
	home := t.TempDir()
	xdgConfig := t.TempDir()
	workspace := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", xdgConfig)

	writeSkill(t, filepath.Join(workspace, ".agents", "skills", "review"), "---\nname: review\ndescription: workspace\n---\n")
	writeSkill(t, filepath.Join(xdgConfig, "harness", "skills", "review"), "---\nname: review\ndescription: config\n---\n")
	writeSkill(t, filepath.Join(home, ".agents", "skills", "dmipeck", "review"), "---\nname: review\ndescription: shared\n---\n")
	writeSkill(t, filepath.Join(xdgConfig, "harness", "skills", "config-wins"), "---\nname: config-wins\ndescription: config\n---\n")
	writeSkill(t, filepath.Join(home, ".agents", "skills", "config-wins"), "---\nname: config-wins\ndescription: shared\n---\n")
	writeSkill(t, filepath.Join(home, ".agents", "skills", "shared", "flattened-name"), "---\nname: flattened-name\ndescription: shared only\n---\n")

	svc := newChatService(&fakeModelStream{}, nil)
	svc.useSessionStore(t.TempDir(), workspace)

	var skills []SkillInfo
	captureStderr(t, func() {
		skills = svc.ListSkills()
	})
	if len(skills) != 3 {
		t.Fatalf("ListSkills = %#v, want 3 Skills", skills)
	}
	want := []SkillInfo{
		{Name: "config-wins", Description: "config"},
		{Name: "flattened-name", Description: "shared only"},
		{Name: "review", Description: "workspace"},
	}
	for i := range want {
		if skills[i] != want[i] {
			t.Fatalf("ListSkills = %#v, want %#v", skills, want)
		}
	}
}

func TestDiscoverSkillsSkipsGitAndNodeModulesDirectories(t *testing.T) {
	root := t.TempDir()
	writeSkill(t, filepath.Join(root, ".git", "hooks"), "---\nname: git-skill\ndescription: Hidden in .git\n---\n")
	writeSkill(t, filepath.Join(root, "node_modules", "pkg"), "---\nname: review\ndescription: Vendored copy\n---\n")
	writeSkill(t, filepath.Join(root, "real", "node_modules", "pkg"), "---\nname: nested-vendored\ndescription: Nested vendored copy\n---\n")
	writeSkill(t, filepath.Join(root, "review"), "---\nname: review\ndescription: Workspace copy\n---\n")

	scan := discoverSkills([]string{root}, defaultSkillsMaxDepth)
	if len(scan.Skills) != 1 || scan.Skills[0].Name != "review" || scan.Skills[0].Description != "Workspace copy" {
		t.Fatalf("Skills = %#v, want only the real Workspace review Skill", scan.Skills)
	}
	if len(scan.Warnings) != 0 {
		t.Fatalf("Warnings = %#v, want none from skipped directories", scan.Warnings)
	}
}

func TestDiscoverSkillsRespectsDepthLimit(t *testing.T) {
	root := t.TempDir()
	writeSkill(t, filepath.Join(root, "a", "b", "c"), "---\nname: at-four\ndescription: Included\n---\n")
	writeSkill(t, filepath.Join(root, "a", "b", "c", "d"), "---\nname: at-five\ndescription: Excluded\n---\n")

	scan := discoverSkills([]string{root}, defaultSkillsMaxDepth)
	if len(scan.Skills) != 1 || scan.Skills[0].Name != "at-four" {
		t.Fatalf("Skills = %#v, want only at-four", scan.Skills)
	}
}

func TestDiscoverSkillsRespectsConfiguredDepth(t *testing.T) {
	root := t.TempDir()
	writeSkill(t, root, "---\nname: at-one\ndescription: One\n---\n")
	writeSkill(t, filepath.Join(root, "a"), "---\nname: at-two\ndescription: Two\n---\n")
	writeSkill(t, filepath.Join(root, "a", "b"), "---\nname: at-three\ndescription: Three\n---\n")

	cases := []struct {
		depth int
		want  []string
	}{
		{depth: 1, want: []string{"at-one"}},
		{depth: 2, want: []string{"at-one", "at-two"}},
		{depth: 3, want: []string{"at-one", "at-three", "at-two"}},
	}
	for _, tc := range cases {
		scan := discoverSkills([]string{root}, tc.depth)
		var names []string
		for _, sk := range scan.Skills {
			names = append(names, sk.Name)
		}
		if len(names) != len(tc.want) {
			t.Fatalf("depth %d: names = %v, want %v", tc.depth, names, tc.want)
		}
		for i := range tc.want {
			if names[i] != tc.want[i] {
				t.Fatalf("depth %d: names = %v, want %v", tc.depth, names, tc.want)
			}
		}
	}
}

func TestDiscoverSkillsPrecedenceAndDeterministicTiebreak(t *testing.T) {
	workspace := t.TempDir()
	config := t.TempDir()
	shared := t.TempDir()
	writeSkill(t, filepath.Join(workspace, ".agents", "skills", "review"), "---\nname: review\ndescription: workspace\n---\n")
	writeSkill(t, filepath.Join(config, "review"), "---\nname: review\ndescription: config\n---\n")
	writeSkill(t, filepath.Join(shared, "a", "review"), "---\nname: review\ndescription: shared-a\n---\n")
	writeSkill(t, filepath.Join(shared, "b", "review"), "---\nname: review\ndescription: shared-b\n---\n")

	scan := discoverSkills([]string{
		filepath.Join(workspace, ".agents", "skills"),
		config,
		shared,
	}, defaultSkillsMaxDepth)
	if len(scan.Skills) != 1 {
		t.Fatalf("Skills = %#v, want 1", scan.Skills)
	}
	if scan.Skills[0].Description != "workspace" {
		t.Fatalf("Description = %q, want workspace", scan.Skills[0].Description)
	}
	if len(scan.Warnings) != 3 {
		t.Fatalf("Warnings = %#v, want 3 shadowed entries", scan.Warnings)
	}

	onlyShared := discoverSkills([]string{shared}, defaultSkillsMaxDepth)
	if len(onlyShared.Skills) != 1 || onlyShared.Skills[0].Description != "shared-a" {
		t.Fatalf("shared-only Skills = %#v, want path-order winner shared-a", onlyShared.Skills)
	}
}

func TestDiscoverSkillsLenientValidation(t *testing.T) {
	root := t.TempDir()
	writeSkill(t, filepath.Join(root, "no-description"), "---\nname: no-description\n---\n")
	writeSkill(t, filepath.Join(root, "broken"), "---\nname: [broken\n---\n")
	writeSkill(t, filepath.Join(root, "missing-name"), "---\ndescription: Falls back to directory\n---\n")
	writeSkill(t, filepath.Join(root, "odd-name"), "---\nname: Odd\ndescription: Cosmetic issue\n---\n")
	writeSkill(t, filepath.Join(root, "plain"), "# No frontmatter\n")

	scan := discoverSkills([]string{root}, defaultSkillsMaxDepth)
	names := map[string]bool{}
	for _, sk := range scan.Skills {
		names[sk.Name] = true
	}
	if len(scan.Skills) != 2 || !names["missing-name"] || !names["Odd"] {
		t.Fatalf("Skills = %#v, want missing-name and Odd", scan.Skills)
	}
	if len(scan.Warnings) != 6 {
		t.Fatalf("Warnings = %#v, want 6 diagnostics", scan.Warnings)
	}
}

func TestDiscoverSkillsWarnsWhenNameDiffersFromDirectory(t *testing.T) {
	root := t.TempDir()
	writeSkill(t, filepath.Join(root, "api"), "---\nname: golang-api\ndescription: OpenAPI Go codegen\n---\n")

	var scan skillScan
	stderr := captureStderr(t, func() {
		scan = discoverSkills([]string{root}, defaultSkillsMaxDepth)
	})
	if len(scan.Skills) != 1 || scan.Skills[0].Name != "golang-api" {
		t.Fatalf("Skills = %#v, want golang-api loaded", scan.Skills)
	}
	if !strings.Contains(stderr, "golang-api") || !strings.Contains(stderr, "does not match") {
		t.Fatalf("stderr = %q, want name/directory mismatch warning", stderr)
	}
}

func TestListSkillsReportsDiscoveryWarningsOnStderr(t *testing.T) {
	workspaceRoot := t.TempDir()
	sharedRoot := t.TempDir()
	writeSkill(t, filepath.Join(workspaceRoot, "review"), "---\nname: review\ndescription: workspace\n---\n")
	writeSkill(t, filepath.Join(sharedRoot, "review"), "---\nname: review\ndescription: shared\n---\n")
	writeSkill(t, filepath.Join(sharedRoot, "no-description"), "---\nname: no-description\n---\n")
	writeSkill(t, filepath.Join(sharedRoot, "broken"), "---\nname: [broken\n---\n")
	writeSkill(t, filepath.Join(sharedRoot, "missing-name"), "---\ndescription: Falls back\n---\n")
	writeSkill(t, filepath.Join(sharedRoot, "different-dir"), "---\nname: actual-name\ndescription: Mismatched name\n---\n")

	svc := newChatService(&fakeModelStream{}, nil)
	svc.skillRoots = func(string) []string { return []string{workspaceRoot, sharedRoot} }

	var got []SkillInfo
	stderr := captureStderr(t, func() {
		got = svc.ListSkills()
	})
	if len(got) != 3 {
		t.Fatalf("ListSkills = %#v, want review, missing-name, actual-name", got)
	}
	if got[0].Name != "actual-name" || got[1].Name != "missing-name" || got[2].Name != "review" || got[2].Description != "workspace" {
		t.Fatalf("ListSkills = %#v", got)
	}
	for _, want := range []string{"missing description", "invalid frontmatter", "missing name", "does not match", "shadowed"} {
		if !strings.Contains(stderr, want) {
			t.Errorf("stderr = %q, missing %q", stderr, want)
		}
	}
}

func TestDiscoverSkillsParsesDisableModelInvocation(t *testing.T) {
	root := t.TempDir()
	writeSkill(t, filepath.Join(root, "manual-only"), "---\nname: manual-only\ndescription: User invoked only\ndisable-model-invocation: true\n---\nBody\n")
	writeSkill(t, filepath.Join(root, "automatic"), "---\nname: automatic\ndescription: Available to the model\n---\nBody\n")

	scan := discoverSkills([]string{root}, defaultSkillsMaxDepth)
	byName := scan.byName()
	manual, ok := byName["manual-only"]
	if !ok {
		t.Fatalf("manual-only missing from %#v", scan.Skills)
	}
	if !manual.DisableModelInvocation || manual.modelInvocable() {
		t.Fatalf("manual-only DisableModelInvocation = %v, modelInvocable = %v; want disabled", manual.DisableModelInvocation, manual.modelInvocable())
	}
	automatic, ok := byName["automatic"]
	if !ok {
		t.Fatalf("automatic missing from %#v", scan.Skills)
	}
	if automatic.DisableModelInvocation || !automatic.modelInvocable() {
		t.Fatalf("automatic DisableModelInvocation = %v, modelInvocable = %v; want enabled", automatic.DisableModelInvocation, automatic.modelInvocable())
	}
}

func TestListSkillsIncludesModelDisabledSkills(t *testing.T) {
	root := t.TempDir()
	writeSkill(t, filepath.Join(root, "manual-only"), "---\nname: manual-only\ndescription: User invoked only\ndisable-model-invocation: true\n---\nBody\n")

	svc := newChatService(&fakeModelStream{}, nil)
	svc.skillRoots = func(string) []string { return []string{root} }

	got := svc.ListSkills()
	if len(got) != 1 || got[0].Name != "manual-only" {
		t.Fatalf("ListSkills = %#v, want model-disabled Skill still listed", got)
	}
}

func TestListSkillsUsesConfiguredMaxDepth(t *testing.T) {
	root := t.TempDir()
	writeSkill(t, root, "---\nname: at-one\ndescription: One\n---\n")
	writeSkill(t, filepath.Join(root, "a"), "---\nname: at-two\ndescription: Two\n---\n")
	writeSkill(t, filepath.Join(root, "a", "b"), "---\nname: at-three\ndescription: Three\n---\n")

	svc := newChatService(&fakeModelStream{}, nil)
	svc.skillRoots = func(string) []string { return []string{root} }
	svc.skillsMaxDepth = 2

	got := svc.ListSkills()
	if len(got) != 2 || got[0].Name != "at-one" || got[1].Name != "at-two" {
		t.Fatalf("ListSkills = %#v, want at-one and at-two", got)
	}
}

func TestListSkillsReturnsWorkspaceSkills(t *testing.T) {
	workspace := t.TempDir()
	root := t.TempDir()
	writeSkill(t, filepath.Join(root, "review"), "---\nname: review\ndescription: Review changes\n---\n")

	svc := newChatService(&fakeModelStream{}, nil)
	svc.skillRoots = func(string) []string { return []string{root} }
	svc.useSessionStore(t.TempDir(), workspace)

	got := svc.ListSkills()
	if len(got) != 1 || got[0].Name != "review" || got[0].Description != "Review changes" {
		t.Fatalf("ListSkills = %#v", got)
	}
}

func skillBlock(name, dir, body string) string {
	return fmt.Sprintf("<skill name=\"%s\" location=\"%s\">\n%s\n</skill>", name, dir, body)
}

func TestAskExpandsInlineSkillCommandsAnywhere(t *testing.T) {
	root := t.TempDir()
	reviewDir := filepath.Join(root, "review")
	grillDir := filepath.Join(root, "grill")
	writeSkill(t, reviewDir, "---\nname: review\ndescription: Review changes\n---\n# Review\nCheck everything.")
	writeSkill(t, grillDir, "---\nname: grill\ndescription: Grill the plan\n---\n# Grill\nAsk questions.")

	review := skillBlock("review", reviewDir, "# Review\nCheck everything.")
	grill := skillBlock("grill", grillDir, "# Grill\nAsk questions.")

	cases := []struct {
		name       string
		question   string
		want       string
		wantSkills []string
	}{
		{
			name:       "whole question",
			question:   "/review",
			want:       review,
			wantSkills: []string{"review"},
		},
		{
			name:       "inside sentence",
			question:   "please /review this PR",
			want:       "please " + review + " this PR",
			wantSkills: []string{"review"},
		},
		{
			name:       "terminated by period",
			question:   "/review.",
			want:       review + ".",
			wantSkills: []string{"review"},
		},
		{
			name:       "terminated by comma",
			question:   "/review, ok",
			want:       review + ", ok",
			wantSkills: []string{"review"},
		},
		{
			name:       "terminated by close paren",
			question:   "/review)",
			want:       review + ")",
			wantSkills: []string{"review"},
		},
		{
			name:       "after newline and before newline",
			question:   "intro\n/review\noutro",
			want:       "intro\n" + review + "\noutro",
			wantSkills: []string{"review"},
		},
		{
			name:       "surrounded by tabs",
			question:   "\t/review\t",
			want:       "\t" + review + "\t",
			wantSkills: []string{"review"},
		},
		{
			name:       "multiple skills in place",
			question:   "Start /review, then /grill.",
			want:       "Start " + review + ", then " + grill + ".",
			wantSkills: []string{"review", "grill"},
		},
		{
			name:       "unknown stays literal beside known",
			question:   "use /nope and /review",
			want:       "use /nope and " + review,
			wantSkills: []string{"review"},
		},
		{
			name:       "unknown only",
			question:   "/nope",
			want:       "/nope",
			wantSkills: nil,
		},
		{
			name:       "path segment",
			question:   "src/review",
			want:       "src/review",
			wantSkills: nil,
		},
		{
			name:       "dot slash path",
			question:   "./review",
			want:       "./review",
			wantSkills: nil,
		},
		{
			name:       "url",
			question:   "http://review",
			want:       "http://review",
			wantSkills: nil,
		},
		{
			name:       "inside parentheses",
			question:   "(/review)",
			want:       "(/review)",
			wantSkills: nil,
		},
		{
			name:       "inside double quotes",
			question:   `"/review"`,
			want:       `"/review"`,
			wantSkills: nil,
		},
		{
			name:       "after alphanumeric",
			question:   "a/review",
			want:       "a/review",
			wantSkills: nil,
		},
		{
			name:       "case sensitive",
			question:   "/Review",
			want:       "/Review",
			wantSkills: nil,
		},
		{
			name:       "double slash",
			question:   "//review",
			want:       "//review",
			wantSkills: nil,
		},
		{
			name:       "following char outside name set",
			question:   "/review_extra",
			want:       review + "_extra",
			wantSkills: []string{"review"},
		},
		{
			name:       "hyphen is part of the name",
			question:   "/review-x",
			want:       "/review-x",
			wantSkills: nil,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			stream := &fakeModelStream{chunks: []string{"ok"}}
			svc := newChatService(stream, nil)
			svc.skillRoots = func(string) []string { return []string{root} }

			if err := svc.Ask(tc.question); err != nil {
				t.Fatalf("Ask: %v", err)
			}
			if got := lastUserContent(stream.requests[0]); got != tc.want {
				t.Fatalf("user content = %q, want %q", got, tc.want)
			}
			turns := svc.liveTranscript()
			if len(turns) != 1 || turns[0].Question != tc.question {
				t.Fatalf("Transcript = %#v, want raw question %q", turns, tc.question)
			}
			if !slices.Equal(turns[0].Skills, tc.wantSkills) {
				t.Fatalf("Skills = %#v, want %#v", turns[0].Skills, tc.wantSkills)
			}
			if strings.Contains(tc.want, "description:") {
				t.Fatalf("test expectation leaked frontmatter")
			}
		})
	}
}

func TestAskLaterTurnReadsEditedSkillFromDisk(t *testing.T) {
	root := t.TempDir()
	skillDir := filepath.Join(root, "review")
	writeSkill(t, skillDir, "---\nname: review\ndescription: Review changes\n---\n# Review\nOld body.")

	stream := &fakeModelStream{chunks: []string{"ok"}}
	svc := newChatService(stream, nil)
	svc.skillRoots = func(string) []string { return []string{root} }

	if err := svc.Ask("/review first"); err != nil {
		t.Fatalf("first Ask: %v", err)
	}
	if got := lastUserContent(stream.requests[0]); !strings.Contains(got, "Old body.") {
		t.Fatalf("first request content = %q, want old Skill body", got)
	}

	writeSkill(t, skillDir, "---\nname: review\ndescription: Review changes\n---\n# Review\nNew body.")
	if err := svc.Ask("follow up"); err != nil {
		t.Fatalf("second Ask: %v", err)
	}
	if len(stream.requests) != 2 {
		t.Fatalf("requests = %d, want 2", len(stream.requests))
	}
	firstUser := firstUserContent(stream.requests[1])
	if !strings.Contains(firstUser, "New body.") || strings.Contains(firstUser, "Old body.") {
		t.Fatalf("replayed first user message = %q, want edited Skill body only", firstUser)
	}
	if !strings.Contains(firstUser, `<skill name="review" location="`+skillDir+`">`) {
		t.Fatalf("replayed first user message = %q, want Skill block with location", firstUser)
	}
	if lastUserContent(stream.requests[1]) != "follow up" {
		t.Fatalf("second user content = %q", lastUserContent(stream.requests[1]))
	}

	if err := os.Remove(filepath.Join(skillDir, skillFileName)); err != nil {
		t.Fatal(err)
	}
	if err := svc.Ask("third"); err != nil {
		t.Fatalf("third Ask: %v", err)
	}
	if len(stream.requests) != 3 {
		t.Fatalf("requests = %d, want 3", len(stream.requests))
	}
	if got := firstUserContent(stream.requests[2]); got != "/review first" {
		t.Fatalf("deleted Skill replay content = %q, want literal /review first", got)
	}
}

func TestReplayExpandsSkillAddedAfterUnknownTokenTurn(t *testing.T) {
	root := t.TempDir()
	stream := &fakeModelStream{chunks: []string{"ok"}}
	svc := newChatService(stream, nil)
	svc.skillRoots = func(string) []string { return []string{root} }

	if err := svc.Ask("/fresh hello"); err != nil {
		t.Fatalf("first Ask: %v", err)
	}
	if got := lastUserContent(stream.requests[0]); got != "/fresh hello" {
		t.Fatalf("first user content = %q, want literal unknown token", got)
	}
	if len(svc.liveTranscript()[0].Skills) != 0 {
		t.Fatalf("Skills = %#v, want none for unknown token", svc.liveTranscript()[0].Skills)
	}

	skillDir := filepath.Join(root, "fresh")
	writeSkill(t, skillDir, "---\nname: fresh\ndescription: Fresh skill\n---\n# Fresh\nNew instructions.")
	if err := svc.Ask("follow up"); err != nil {
		t.Fatalf("second Ask: %v", err)
	}
	if len(stream.requests) != 2 {
		t.Fatalf("requests = %d, want 2", len(stream.requests))
	}
	block := skillBlock("fresh", skillDir, "# Fresh\nNew instructions.")
	if got := firstUserContent(stream.requests[1]); got != block+" hello" {
		t.Fatalf("replayed first user message = %q, want %q", got, block+" hello")
	}
}

func TestSessionPersistsRawQuestionAndSkillNamesThenReplaysLive(t *testing.T) {
	store := t.TempDir()
	workspace := t.TempDir()
	root := t.TempDir()
	reviewDir := filepath.Join(root, "review")
	grillDir := filepath.Join(root, "grill")
	writeSkill(t, reviewDir, "---\nname: review\ndescription: Review changes\n---\n# Review\nCheck everything.")
	writeSkill(t, grillDir, "---\nname: grill\ndescription: Grill the plan\n---\n# Grill\nAsk questions.")
	question := "please /review and /grill first"

	stream := &fakeModelStream{chunks: []string{"first answer"}}
	svc := newChatService(stream, nil)
	svc.skillRoots = func(string) []string { return []string{root} }
	svc.useSessionStore(store, workspace)
	if err := svc.Ask(question); err != nil {
		t.Fatalf("Ask: %v", err)
	}

	raw, err := os.ReadFile(sessionPath(store, workspace, svc.sessions[svc.sessionID].ID))
	if err != nil {
		t.Fatalf("ReadFile: %v", err)
	}
	jsonl := string(raw)
	if !strings.Contains(jsonl, `"question":"please /review and /grill first"`) {
		t.Fatalf("session JSONL = %s, want raw question stored", jsonl)
	}
	if !strings.Contains(jsonl, `"skills":["review","grill"]`) {
		t.Fatalf("session JSONL = %s, want Skill names stored", jsonl)
	}
	if strings.Contains(jsonl, "Check everything.") || strings.Contains(jsonl, "Ask questions.") {
		t.Fatalf("session JSONL = %s, must not store expanded Skill bodies", jsonl)
	}

	writeSkill(t, reviewDir, "---\nname: review\ndescription: Review changes\n---\n# Review\nEdited body.")

	reopenedStream := &fakeModelStream{chunks: []string{"second answer"}}
	reopened := newChatService(reopenedStream, nil)
	reopened.skillRoots = func(string) []string { return []string{root} }
	reopened.useSessionStore(store, workspace)
	_, views := reopened.CurrentSession()
	if len(views) != 1 || views[0].Question != question || !slices.Equal(views[0].Skills, []string{"review", "grill"}) {
		t.Fatalf("resumed turns = %#v", views)
	}
	if err := reopened.Ask("follow up"); err != nil {
		t.Fatalf("Ask after resume: %v", err)
	}
	if len(reopenedStream.requests) != 1 {
		t.Fatalf("requests = %d, want 1", len(reopenedStream.requests))
	}
	resumedFirst := firstUserContent(reopenedStream.requests[0])
	if !strings.Contains(resumedFirst, "Edited body.") {
		t.Fatalf("resumed first user message = %q, want re-expanded edited Skill body", resumedFirst)
	}
	if !strings.Contains(resumedFirst, skillBlock("review", reviewDir, "# Review\nEdited body.")) {
		t.Fatalf("resumed first user message = %q, want inline Skill block", resumedFirst)
	}
	if !strings.Contains(resumedFirst, skillBlock("grill", grillDir, "# Grill\nAsk questions.")) {
		t.Fatalf("resumed first user message = %q, want second Skill block", resumedFirst)
	}
}
