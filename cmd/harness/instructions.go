package main

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

const (
	// agentsDepthEnv is the spec-mandated AGENTS.md depth knob: 1 global only,
	// 2 adds llms.txt and .agents/AGENTS.md, 3 adds root AGENTS.md, 4 matches 3
	// because Harness does not traverse subfolder AGENTS.md files.
	agentsDepthEnv     = "AGENTS_DEPTH"
	defaultAgentsDepth = 3
)

// systemPrompt composes one Turn's system message from the Workspace instruction
// tiers; later sections such as the Skill catalog follow the same ordering.
func (s *ChatService) systemPrompt(workspace string, skills []skill) string {
	sections := make([]string, 0, 2)
	if instructions := loadAgentsInstructions(workspace); instructions != "" {
		sections = append(sections, instructions)
	}
	if catalog := renderSkillCatalog(skills); catalog != "" {
		sections = append(sections, catalog)
	}
	return strings.Join(sections, "\n\n")
}

func renderSkillCatalog(skills []skill) string {
	invocable := make([]skill, 0, len(skills))
	for _, sk := range skills {
		if sk.modelInvocable() {
			invocable = append(invocable, sk)
		}
	}
	if len(invocable) == 0 {
		return ""
	}
	sort.SliceStable(invocable, func(i, j int) bool {
		return invocable[i].Name < invocable[j].Name
	})
	var b strings.Builder
	b.WriteString("## Skills\n\n")
	b.WriteString("Call the `skill` Tool with a Skill's name when a task matches one of these Skills.\n\n")
	for _, sk := range invocable {
		b.WriteString(fmt.Sprintf("- `%s`: %s\n", sk.Name, sk.Description))
	}
	return strings.TrimRight(b.String(), "\n")
}

func loadAgentsInstructions(workspace string) string {
	home, _ := os.UserHomeDir()
	return renderInstructionTiers(agentsTierPaths(workspace, home, agentsDepth()))
}

func agentsDepth() int {
	raw := strings.TrimSpace(os.Getenv(agentsDepthEnv))
	if raw == "" {
		return defaultAgentsDepth
	}
	depth, err := strconv.Atoi(raw)
	if err != nil || depth < 1 || depth > 4 {
		return defaultAgentsDepth
	}
	return depth
}

func agentsTierPaths(workspace, home string, depth int) []string {
	paths := make([]string, 0, 4)
	if home != "" {
		paths = append(paths, filepath.Join(home, ".agents", "AGENTS.md"))
	}
	if workspace == "" || depth < 2 {
		return paths
	}
	paths = append(paths,
		filepath.Join(workspace, "llms.txt"),
		filepath.Join(workspace, ".agents", "AGENTS.md"),
	)
	if depth >= 3 {
		paths = append(paths, filepath.Join(workspace, "AGENTS.md"))
	}
	return paths
}

func renderInstructionTiers(paths []string) string {
	sections := make([]string, 0, len(paths))
	for _, path := range paths {
		content, err := os.ReadFile(path)
		if err != nil {
			continue
		}
		trimmed := strings.TrimSpace(string(content))
		if trimmed == "" {
			continue
		}
		sections = append(sections, "## "+path+"\n\n"+trimmed)
	}
	return strings.Join(sections, "\n\n")
}
