package main

import (
	"os"
	"path/filepath"
	"strings"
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
	var paths []string
	if workspace != "" {
		paths = append(paths, filepath.Join(workspace, "AGENTS.md"))
	}
	return renderInstructionTiers(paths)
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
