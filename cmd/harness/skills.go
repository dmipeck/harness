package main

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"

	"go.yaml.in/yaml/v3"
)

const (
	skillFileName = "SKILL.md"
)

// SkillInfo is one discovered Skill shown in the Skill picker.
type SkillInfo struct {
	Name        string `json:"name"`
	Description string `json:"description"`
}

type skill struct {
	Name                   string
	Description            string
	Dir                    string
	Body                   string
	DisableModelInvocation bool
}

// modelInvocable reports whether the Skill catalog and skill Tool may use this Skill.
func (sk skill) modelInvocable() bool {
	return !sk.DisableModelInvocation
}

type skillScan struct {
	Skills   []skill
	Warnings []string
}

func (scan *skillScan) warn(format string, args ...any) {
	warning := fmt.Sprintf(format, args...)
	scan.Warnings = append(scan.Warnings, warning)
	fmt.Fprintln(os.Stderr, warning)
}

func (scan skillScan) byName() map[string]skill {
	byName := make(map[string]skill, len(scan.Skills))
	for _, sk := range scan.Skills {
		byName[sk.Name] = sk
	}
	return byName
}

func defaultSkillRoots(workspace string) []string {
	roots := make([]string, 0, 3)
	if strings.TrimSpace(workspace) != "" {
		roots = append(roots, filepath.Join(workspace, ".agents", "skills"))
	}
	if dir, err := os.UserConfigDir(); err == nil && dir != "" {
		roots = append(roots, filepath.Join(dir, "harness", "skills"))
	}
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		roots = append(roots, filepath.Join(home, ".agents", "skills"))
	}
	return roots
}

// discoverSkills scans skill roots in precedence order; earlier roots win name collisions.
func discoverSkills(roots []string, maxDepth int) skillScan {
	if maxDepth <= 0 {
		maxDepth = defaultSkillsMaxDepth
	}
	var scan skillScan
	winners := map[string]string{}
	for _, root := range roots {
		if strings.TrimSpace(root) == "" {
			continue
		}
		for _, path := range findSkillFiles(root, maxDepth) {
			sk, warnings, ok := loadSkillFile(path)
			for _, warning := range warnings {
				scan.warn("%s", warning)
			}
			if !ok {
				continue
			}
			if winner, exists := winners[sk.Name]; exists {
				scan.warn("Skill %q at %s shadowed by %s", sk.Name, path, winner)
				continue
			}
			winners[sk.Name] = path
			scan.Skills = append(scan.Skills, sk)
		}
	}
	sort.Slice(scan.Skills, func(i, j int) bool {
		return scan.Skills[i].Name < scan.Skills[j].Name
	})
	return scan
}

func findSkillFiles(root string, maxDepth int) []string {
	root = resolveSkillRoot(root)
	var paths []string
	_ = filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil || path == root {
			return nil
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return nil
		}
		depth := strings.Count(filepath.ToSlash(rel), "/") + 1
		if entry.IsDir() {
			if entry.Name() == ".git" || entry.Name() == "node_modules" {
				return filepath.SkipDir
			}
			if depth >= maxDepth {
				return filepath.SkipDir
			}
			return nil
		}
		if depth > maxDepth || entry.Name() != skillFileName {
			return nil
		}
		paths = append(paths, path)
		return nil
	})
	sort.Strings(paths)
	return paths
}

// resolveSkillRoot follows a symlinked root, since shared Skill installs are
// commonly linked (e.g. ~/.agents/skills -> dotfiles/skills). Nested symlinks
// are left untouched so walking cannot loop.
func resolveSkillRoot(root string) string {
	info, err := os.Lstat(root)
	if err != nil || info.Mode()&os.ModeSymlink == 0 {
		return root
	}
	resolved, err := filepath.EvalSymlinks(root)
	if err != nil {
		return root
	}
	return resolved
}

func loadSkillFile(path string) (skill, []string, bool) {
	content, err := os.ReadFile(path)
	if err != nil {
		return skill{}, []string{fmt.Sprintf("Skill %s: %v", path, err)}, false
	}
	meta, body, ok := splitSkillFrontmatter(string(content))
	if !ok {
		return skill{}, []string{fmt.Sprintf("Skill %s: missing frontmatter", path)}, false
	}
	var front struct {
		Name                   string `yaml:"name"`
		Description            string `yaml:"description"`
		DisableModelInvocation bool   `yaml:"disable-model-invocation"`
	}
	if err := yaml.Unmarshal([]byte(meta), &front); err != nil {
		return skill{}, []string{fmt.Sprintf("Skill %s: invalid frontmatter: %v", path, err)}, false
	}
	dir := filepath.Dir(path)
	var warnings []string
	name := strings.TrimSpace(front.Name)
	if name == "" {
		name = filepath.Base(dir)
		warnings = append(warnings, fmt.Sprintf("Skill %s: missing name; using directory name %q", path, name))
	} else if !validSkillName(name) {
		warnings = append(warnings, fmt.Sprintf("Skill %s: name %q should use lowercase letters, digits, and hyphens", path, name))
	}
	if dirName := filepath.Base(dir); name != dirName {
		warnings = append(warnings, fmt.Sprintf("Skill %s: name %q does not match directory name %q", path, name, dirName))
	}
	description := strings.TrimSpace(front.Description)
	if description == "" {
		return skill{}, append(warnings, fmt.Sprintf("Skill %s: missing description", path)), false
	}
	return skill{
		Name:                   name,
		Description:            description,
		Dir:                    dir,
		Body:                   strings.TrimSpace(body),
		DisableModelInvocation: front.DisableModelInvocation,
	}, warnings, true
}

func splitSkillFrontmatter(content string) (string, string, bool) {
	content = strings.TrimPrefix(content, "\ufeff")
	lines := strings.SplitAfter(content, "\n")
	if len(lines) == 0 || strings.TrimSpace(lines[0]) != "---" {
		return "", "", false
	}
	for i := 1; i < len(lines); i++ {
		if strings.TrimSpace(lines[i]) == "---" {
			return strings.Join(lines[1:i], ""), strings.Join(lines[i+1:], ""), true
		}
	}
	return "", "", false
}

func validSkillName(name string) bool {
	if name == "" || len(name) > 64 {
		return false
	}
	for _, r := range name {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '-' {
			continue
		}
		return false
	}
	return true
}

// skillCommand is one recognized /name token in a typed question.
type skillCommand struct {
	Name  string
	Start int
	End   int
}

// parseSkillCommands finds every /name Skill command anywhere in a question.
// The preceding boundary is start-of-question or whitespace; the name ends at
// end-of-question or any character outside [a-z0-9-]. Matching is case-sensitive.
func parseSkillCommands(question string) []skillCommand {
	var commands []skillCommand
	for i := 0; i < len(question); i++ {
		if question[i] != '/' {
			continue
		}
		if i > 0 {
			prev, _ := utf8.DecodeLastRuneInString(question[:i])
			if !unicode.IsSpace(prev) {
				continue
			}
		}
		j := i + 1
		for j < len(question) && isSkillNameByte(question[j]) {
			j++
		}
		if j == i+1 {
			continue
		}
		commands = append(commands, skillCommand{Name: question[i+1 : j], Start: i, End: j})
		i = j - 1
	}
	return commands
}

func isSkillNameByte(b byte) bool {
	return (b >= 'a' && b <= 'z') || (b >= '0' && b <= '9') || b == '-'
}

// inlineBlock renders the Skill content the model sees when a Skill command expands in place.
func (sk skill) inlineBlock() string {
	return fmt.Sprintf("<skill name=%q location=%q>\n%s\n</skill>", sk.Name, sk.Dir, sk.Body)
}

// expandSkillCommands replaces every recognized Skill command with its live Skill block.
// Unknown names stay literal, and all surrounding text is left untouched.
func expandSkillCommands(question string, skills map[string]skill) string {
	commands := parseSkillCommands(question)
	if len(commands) == 0 {
		return question
	}
	var b strings.Builder
	last := 0
	expanded := false
	for _, cmd := range commands {
		sk, ok := skills[cmd.Name]
		if !ok {
			continue
		}
		b.WriteString(question[last:cmd.Start])
		b.WriteString(sk.inlineBlock())
		last = cmd.End
		expanded = true
	}
	if !expanded {
		return question
	}
	b.WriteString(question[last:])
	return b.String()
}

// skillCommandNames returns the discovered Skill names used by a typed question, in first-use order.
func skillCommandNames(question string, skills map[string]skill) []string {
	seen := map[string]bool{}
	var names []string
	for _, cmd := range parseSkillCommands(question) {
		if _, ok := skills[cmd.Name]; !ok || seen[cmd.Name] {
			continue
		}
		seen[cmd.Name] = true
		names = append(names, cmd.Name)
	}
	return names
}

func transcriptNeedsSkills(turns []chatTurn) bool {
	for _, turn := range turns {
		if len(turn.Skills) > 0 || len(parseSkillCommands(turn.Question)) > 0 {
			return true
		}
	}
	return false
}

// ListSkills returns the Skills discovered for the open Workspace, sorted by name.
func (s *ChatService) ListSkills() []SkillInfo {
	s.mu.Lock()
	workspace := s.workspace
	if workspace == "" {
		workspace = defaultWorkspace()
	}
	roots := s.skillRootsLocked(workspace)
	depth := s.skillMaxDepthLocked()
	s.mu.Unlock()

	scan := discoverSkills(roots, depth)
	infos := make([]SkillInfo, 0, len(scan.Skills))
	for _, sk := range scan.Skills {
		infos = append(infos, SkillInfo{Name: sk.Name, Description: sk.Description})
	}
	return infos
}

// skillResult rebuilds a Skill's current inline block from disk for a live Tool
// result or a replayed trace. A disappeared or invalid file becomes an
// unavailable result so persisted Tool calls stay paired.
func skillResult(name string, skills map[string]skill, live bool) string {
	sk, ok := skills[name]
	if !ok {
		if live {
			return fmt.Sprintf("Error: unknown Skill %q.", name)
		}
		return fmt.Sprintf("Error: Skill %q is unavailable.", name)
	}
	fresh, _, ok := loadSkillFile(filepath.Join(sk.Dir, skillFileName))
	if !ok {
		return fmt.Sprintf("Error: Skill %q is unavailable.", name)
	}
	if live && !fresh.modelInvocable() {
		return fmt.Sprintf("Error: Skill %q cannot be invoked by the model.", name)
	}
	return fresh.inlineBlock()
}

func skillToolResult(name string, skills map[string]skill) string {
	return skillResult(name, skills, true)
}

func skillReplayResult(name string, skills map[string]skill) string {
	return skillResult(name, skills, false)
}

func (s *ChatService) skillRootsLocked(workspace string) []string {
	if s.skillRoots != nil {
		return s.skillRoots(workspace)
	}
	return defaultSkillRoots(workspace)
}

func (s *ChatService) skillMaxDepthLocked() int {
	if s.skillsMaxDepth > 0 {
		return s.skillsMaxDepth
	}
	return defaultSkillsMaxDepth
}
