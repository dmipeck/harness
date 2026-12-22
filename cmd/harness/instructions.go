package main

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

const (
	agentsDepthEnv     = "AGENTS_DEPTH"
	defaultAgentsDepth = 3
)

// systemPrompt composes one Turn's system message from the Workspace instruction
// tiers; later sections such as the Skill catalog follow the same ordering.
func (s *ChatService) systemPrompt(workspace string) string {
	sections := make([]string, 0, 1)
	if instructions := loadAgentsInstructions(workspace); instructions != "" {
		sections = append(sections, instructions)
	}
	return strings.Join(sections, "\n\n")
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
