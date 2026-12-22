package main

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"go.yaml.in/yaml/v3"
)

const (
	skillFileName         = "SKILL.md"
	skillResourceMaxCount = 50
	skillResourceMaxBytes = 4096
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

// content renders the Skill body with its directory and a capped resource listing for the model.
func (sk skill) content() string {
	var b strings.Builder
	b.WriteString(`<skill_content name="`)
	b.WriteString(sk.Name)
	b.WriteString("\">\n")
	b.WriteString("<skill_dir>")
	b.WriteString(sk.Dir)
	b.WriteString("</skill_dir>\n")
	if resources := listSkillResources(sk.Dir); len(resources) > 0 {
		b.WriteString("<resources>\n")
		for _, resource := range resources {
			b.WriteString("- ")
			b.WriteString(resource)
			b.WriteString("\n")
		}
		b.WriteString("</resources>\n")
	}
	b.WriteString("\n")
	b.WriteString(sk.Body)
	b.WriteString("\n</skill_content>")
	return b.String()
}

func listSkillResources(dir string) []string {
	var resources []string
	total := 0
	_ = filepath.WalkDir(dir, func(path string, entry fs.DirEntry, err error) error {
		if err != nil || path == dir || entry.IsDir() {
			return nil
		}
		rel, err := filepath.Rel(dir, path)
		if err != nil {
			return nil
		}
		rel = filepath.ToSlash(rel)
		if rel == skillFileName {
			return nil
		}
		if len(resources) >= skillResourceMaxCount || total+len(rel)+3 > skillResourceMaxBytes {
			return fs.SkipAll
		}
		total += len(rel) + 3
		resources = append(resources, rel)
		return nil
	})
	sort.Strings(resources)
	return resources
}

// splitSkillCommand returns the leading /name token and the rest of the typed question.
func splitSkillCommand(question string) (string, string) {
	if !strings.HasPrefix(question, "/") {
		return "", question
	}
	rest := question[1:]
	end := strings.IndexAny(rest, " \t\r\n")
	if end < 0 {
		return rest, ""
	}
	return rest[:end], strings.TrimSpace(rest[end:])
}

func typedSkillCommand(question, name string) (string, bool) {
	token, remainder := splitSkillCommand(question)
	if token != name {
		return "", false
	}
	return remainder, true
}

func (sk skill) userContent(remainder string) string {
	content := sk.content()
	if remainder == "" {
		return content
	}
	return content + "\n\n" + remainder
}

func turnUserContent(turn chatTurn, skills map[string]skill) string {
	if turn.Skill == "" {
		return turn.Question
	}
	sk, ok := skills[turn.Skill]
	if !ok {
		return turn.Question
	}
	remainder, matched := typedSkillCommand(turn.Question, turn.Skill)
	if !matched {
		remainder = turn.Question
	}
	return sk.userContent(remainder)
}

func transcriptHasSkill(turns []chatTurn) bool {
	for _, turn := range turns {
		if turn.Skill != "" {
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
