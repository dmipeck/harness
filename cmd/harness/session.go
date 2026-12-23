package main

import (
	"bufio"
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const sessionRecordVersion = 1

// SessionInfo is one Session the window can list or open.
type SessionInfo struct {
	ID             string `json:"id"`
	Title          string `json:"title"`
	Busy           bool   `json:"busy"`
	PendingCommand string `json:"pendingCommand,omitempty"`
}

// SessionTurnView is one finished Turn shown after switch or resume.
type SessionTurnView struct {
	Question  string             `json:"question"`
	Skills    []string           `json:"skills,omitempty"`
	Answer    string             `json:"answer"`
	Reasoning string             `json:"reasoning,omitempty"`
	Error     string             `json:"error,omitempty"`
	Traces    []SessionTraceView `json:"traces"`
}

// SessionTraceView is one Tool trace on a finished Turn.
type SessionTraceView struct {
	Kind             string `json:"kind"`
	Skill            string `json:"skill,omitempty"`
	Command          string `json:"command,omitempty"`
	Approved         bool   `json:"approved,omitempty"`
	YOLO             bool   `json:"yolo,omitempty"`
	Output           string `json:"output,omitempty"`
	Error            string `json:"error,omitempty"`
	ReasoningContent string `json:"reasoningContent,omitempty"`
}

type sessionRecord struct {
	V         int         `json:"v"`
	Kind      string      `json:"kind"`
	ID        string      `json:"id,omitempty"`
	Title     string      `json:"title,omitempty"`
	UpdatedAt time.Time   `json:"updated_at,omitempty"`
	Question  string      `json:"question,omitempty"`
	Skills    []string    `json:"skills,omitempty"`
	Skill     string      `json:"skill,omitempty"`
	Answer    string      `json:"answer,omitempty"`
	Reasoning string      `json:"reasoning,omitempty"`
	Error     string      `json:"error,omitempty"`
	Traces    []toolTrace `json:"traces,omitempty"`
}

type sessionEntry struct {
	ID        string
	Workspace string
	Title     string
	UpdatedAt time.Time
	Persisted bool
	Turns     []chatTurn

	// Live Turn state for this Session (parallel Asks keep state here, not on ChatService).
	Transcript     []chatTurn
	cancel         context.CancelFunc
	activeTurn     int
	canceledTurn   int
	finishedTurn   int
	askRunning     bool
	streamReturned bool
	pending        chan commandDecision
	pendingCommand string
}

// useSessionStore scopes Sessions to workspace under root and resumes the latest, or opens a new empty Session.
func (s *ChatService) useSessionStore(root, workspace string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.sessionRoot = root
	s.openWorkspaceLocked(workspace)
}

// CurrentWorkspace returns the Workspace path Sessions and Tools are scoped to.
func (s *ChatService) CurrentWorkspace() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.workspace
}

// SetWorkspace switches the open Workspace. It opens that Workspace’s latest Session
// (or a new empty Session if none) and leaves other Workspaces’ Sessions on disk.
func (s *ChatService) SetWorkspace(workspace string) (SessionInfo, []SessionTurnView, error) {
	cleaned := filepath.Clean(strings.TrimSpace(workspace))
	if cleaned == "" || cleaned == "." {
		return SessionInfo{}, nil, errors.New("Workspace must not be empty")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if cleaned == s.workspace && s.sessionID != "" {
		entry := s.sessions[s.sessionID]
		return s.sessionInfoLocked(entry), entry.viewTurns(), nil
	}
	info := s.openWorkspaceLocked(cleaned)
	entry := s.sessions[s.sessionID]
	return info, entry.viewTurns(), nil
}

func (s *ChatService) openWorkspaceLocked(workspace string) SessionInfo {
	s.workspace = workspace
	s.sessionID = ""
	if s.sessions == nil {
		s.sessions = map[string]*sessionEntry{}
	}

	var best *sessionEntry
	for _, entry := range s.sessions {
		if entry.Workspace != workspace {
			continue
		}
		if best == nil || sessionMoreRecent(entry, best) {
			best = entry
		}
	}

	if s.sessionRoot != "" {
		latest, err := loadLatestSession(s.sessionRoot, workspace)
		if err == nil && latest != nil {
			if existing := s.sessions[latest.ID]; existing != nil {
				if best == nil || sessionMoreRecent(existing, best) {
					best = existing
				}
			} else if best == nil || sessionMoreRecent(latest, best) {
				s.sessions[latest.ID] = latest
				best = latest
			}
		}
	}

	if best != nil {
		s.sessionID = best.ID
		return s.sessionInfoLocked(best)
	}
	return s.openNewSessionLocked()
}

func sessionMoreRecent(a, b *sessionEntry) bool {
	if a == nil {
		return false
	}
	if b == nil {
		return true
	}
	return a.UpdatedAt.After(b.UpdatedAt)
}

// CreateSession opens a new empty Session for the current Workspace. No file until a Turn finishes.
func (s *ChatService) CreateSession() SessionInfo {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.openNewSessionLocked()
}

// ListSessions returns Sessions for the current Workspace, including an empty open Session.
func (s *ChatService) ListSessions() []SessionInfo {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.sessionRoot == "" {
		if s.sessionID == "" {
			return nil
		}
		return []SessionInfo{s.sessionInfoLocked(s.sessions[s.sessionID])}
	}
	persisted, _ := listPersistedSessions(s.sessionRoot, s.workspace)
	seen := map[string]bool{}
	out := make([]SessionInfo, 0, len(persisted)+len(s.sessions))
	for _, entry := range persisted {
		seen[entry.ID] = true
		local := s.sessions[entry.ID]
		if local != nil && local.Workspace == s.workspace {
			out = append(out, s.sessionInfoLocked(local))
			continue
		}
		out = append(out, SessionInfo{ID: entry.ID, Title: entry.Title})
	}
	for _, entry := range s.sessions {
		if entry.Workspace != s.workspace || seen[entry.ID] {
			continue
		}
		// Empty non-persisted Sessions stay listable until the user deletes them.
		out = append(out, s.sessionInfoLocked(entry))
	}
	return out
}

// CurrentSession returns the open Session and its Turns (including an in-flight Turn).
func (s *ChatService) CurrentSession() (SessionInfo, []SessionTurnView) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.sessionID == "" {
		s.openNewSessionLocked()
	}
	entry := s.sessions[s.sessionID]
	return s.sessionInfoLocked(entry), entry.viewTurns()
}

// SwitchSession opens the named Session for the current Workspace and returns its Turns.
func (s *ChatService) SwitchSession(id string) ([]SessionTurnView, error) {
	if strings.TrimSpace(id) == "" {
		return nil, errors.New("Session id must not be empty")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if id == s.sessionID {
		entry := s.sessions[s.sessionID]
		return entry.viewTurns(), nil
	}
	if entry, ok := s.sessions[id]; ok {
		s.sessionID = entry.ID
		return entry.viewTurns(), nil
	}
	loaded, err := loadSession(s.sessionRoot, s.workspace, id)
	if err != nil {
		return nil, err
	}
	if loaded == nil {
		return nil, errors.New("Session not found")
	}
	s.sessions[loaded.ID] = loaded
	s.sessionID = loaded.ID
	return loaded.viewTurns(), nil
}

func (s *ChatService) sessionInfoLocked(entry *sessionEntry) SessionInfo {
	if entry == nil {
		return SessionInfo{}
	}
	return SessionInfo{
		ID:             entry.ID,
		Title:          entry.Title,
		Busy:           entry.askRunning,
		PendingCommand: entry.pendingCommand,
	}
}

// RenameSession updates the Session title shown in the panel and store metadata.
func (s *ChatService) RenameSession(id, title string) (SessionInfo, error) {
	if strings.TrimSpace(id) == "" {
		return SessionInfo{}, errors.New("Session id must not be empty")
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	entry, err := s.resolveSessionLocked(id)
	if err != nil {
		return SessionInfo{}, err
	}
	entry.Title = title
	entry.UpdatedAt = time.Now().UTC()
	if entry.Persisted && s.sessionRoot != "" {
		if err := writeSessionMeta(s.sessionRoot, entry.Workspace, entry); err != nil {
			return SessionInfo{}, err
		}
	}
	return s.sessionInfoLocked(entry), nil
}

// DeleteSession permanently removes the Session JSONL. If it was open, opens a new empty Session.
func (s *ChatService) DeleteSession(id string) error {
	if strings.TrimSpace(id) == "" {
		return errors.New("Session id must not be empty")
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	entry, err := s.resolveSessionLocked(id)
	if err != nil {
		return err
	}
	wasOpen := id == s.sessionID
	if entry.Persisted && s.sessionRoot != "" {
		path := sessionPath(s.sessionRoot, entry.Workspace, id)
		if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
			return err
		}
	}
	delete(s.sessions, id)
	if wasOpen {
		s.openNewSessionLocked()
	}
	return nil
}

func (s *ChatService) resolveSessionLocked(id string) (*sessionEntry, error) {
	if entry, ok := s.sessions[id]; ok {
		return entry, nil
	}
	if s.sessionRoot == "" {
		return nil, errors.New("Session not found")
	}
	loaded, err := loadSession(s.sessionRoot, s.workspace, id)
	if err != nil {
		return nil, err
	}
	if loaded == nil {
		return nil, errors.New("Session not found")
	}
	s.sessions[loaded.ID] = loaded
	return loaded, nil
}

func newSessionID() string {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return hex.EncodeToString([]byte(time.Now().UTC().Format("20060102150405.000000000")))
	}
	return hex.EncodeToString(b[:])
}

func (s *ChatService) openNewSessionLocked() SessionInfo {
	if s.sessions == nil {
		s.sessions = map[string]*sessionEntry{}
	}
	id := newSessionID()
	entry := &sessionEntry{ID: id, Workspace: s.workspace}
	s.sessions[id] = entry
	s.sessionID = id
	return s.sessionInfoLocked(entry)
}

func (s *ChatService) persistFinishedTurnLocked(entry *sessionEntry, turn chatTurn) error {
	if s.sessionRoot == "" || entry == nil {
		return nil
	}
	workspace := entry.Workspace
	if workspace == "" {
		workspace = s.workspace
	}
	if entry.Title == "" {
		entry.Title = turn.Question
	}
	entry.UpdatedAt = time.Now().UTC()
	if err := appendSessionTurn(s.sessionRoot, workspace, entry, turn); err != nil {
		return err
	}
	entry.Persisted = true
	entry.Turns = append(append([]chatTurn(nil), entry.Turns...), turn)
	return nil
}

func (e *sessionEntry) viewTurns() []SessionTurnView {
	if e == nil {
		return nil
	}
	out := make([]SessionTurnView, 0, len(e.Transcript))
	for i, turn := range e.Transcript {
		inFlight := e.askRunning && i == len(e.Transcript)-1
		hasFailedCommand := false
		for _, trace := range turn.Traces {
			if trace.Error != "" {
				hasFailedCommand = true
				break
			}
		}
		if turn.Answer == "" && !inFlight && !hasFailedCommand {
			continue
		}
		traces := make([]SessionTraceView, 0, len(turn.Traces))
		for _, trace := range normalizeLegacyTraces(turn.Traces) {
			traces = append(traces, SessionTraceView{
				Kind:             trace.Kind,
				Skill:            trace.Skill,
				Command:          trace.Command,
				Approved:         trace.Approved,
				YOLO:             trace.YOLO,
				Output:           trace.Output,
				Error:            trace.Error,
				ReasoningContent: trace.ReasoningContent,
			})
		}
		out = append(out, SessionTurnView{
			Question:  turn.Question,
			Skills:    append([]string(nil), turn.Skills...),
			Answer:    turn.Answer,
			Reasoning: turn.Reasoning,
			Error:     turn.Error,
			Traces:    traces,
		})
	}
	return out
}

// normalizeLegacyTraces tags pre-kind shell trace records without mutating the source.
func normalizeLegacyTraces(traces []toolTrace) []toolTrace {
	if len(traces) == 0 {
		return traces
	}
	out := make([]toolTrace, len(traces))
	copy(out, traces)
	for i := range out {
		if out[i].Kind == "" {
			out[i].Kind = traceKindShell
		}
	}
	return out
}

func workspaceKey(workspace string) string {
	cleaned := filepath.Clean(workspace)
	return base64.RawURLEncoding.EncodeToString([]byte(cleaned))
}

func sessionDir(root, workspace string) string {
	return filepath.Join(root, workspaceKey(workspace))
}

func sessionPath(root, workspace, id string) string {
	return filepath.Join(sessionDir(root, workspace), id+".jsonl")
}

func appendSessionTurn(root, workspace string, entry *sessionEntry, turn chatTurn) error {
	dir := sessionDir(root, workspace)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	path := sessionPath(root, workspace, entry.ID)
	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	defer f.Close()

	enc := json.NewEncoder(f)
	info, err := os.Stat(path)
	if err != nil {
		return err
	}
	if info.Size() == 0 {
		if err := enc.Encode(sessionRecord{
			V:         sessionRecordVersion,
			Kind:      "session",
			ID:        entry.ID,
			Title:     entry.Title,
			UpdatedAt: entry.UpdatedAt,
		}); err != nil {
			return err
		}
	} else {
		if err := enc.Encode(sessionRecord{
			V:         sessionRecordVersion,
			Kind:      "meta",
			Title:     entry.Title,
			UpdatedAt: entry.UpdatedAt,
		}); err != nil {
			return err
		}
	}
	return enc.Encode(sessionRecord{
		V:         sessionRecordVersion,
		Kind:      "turn",
		Question:  turn.Question,
		Skills:    turn.Skills,
		Answer:    turn.Answer,
		Reasoning: turn.Reasoning,
		Error:     turn.Error,
		Traces:    turn.Traces,
	})
}

func writeSessionMeta(root, workspace string, entry *sessionEntry) error {
	path := sessionPath(root, workspace, entry.ID)
	f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	defer f.Close()
	return json.NewEncoder(f).Encode(sessionRecord{
		V:         sessionRecordVersion,
		Kind:      "meta",
		Title:     entry.Title,
		UpdatedAt: entry.UpdatedAt,
	})
}

func listPersistedSessions(root, workspace string) ([]*sessionEntry, error) {
	dir := sessionDir(root, workspace)
	entries, err := os.ReadDir(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	out := make([]*sessionEntry, 0, len(entries))
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".jsonl") {
			continue
		}
		id := strings.TrimSuffix(entry.Name(), ".jsonl")
		loaded, err := loadSession(root, workspace, id)
		if err != nil || loaded == nil {
			continue
		}
		out = append(out, loaded)
	}
	return out, nil
}

func loadLatestSession(root, workspace string) (*sessionEntry, error) {
	all, err := listPersistedSessions(root, workspace)
	if err != nil {
		return nil, err
	}
	var latest *sessionEntry
	for _, entry := range all {
		if latest == nil || entry.UpdatedAt.After(latest.UpdatedAt) {
			latest = entry
		}
	}
	return latest, nil
}

func loadSession(root, workspace, id string) (*sessionEntry, error) {
	path := sessionPath(root, workspace, id)
	f, err := os.Open(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	defer f.Close()

	entry := &sessionEntry{ID: id, Workspace: workspace, Persisted: true}
	scanner := bufio.NewScanner(f)
	scanner.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		var rec sessionRecord
		if err := json.Unmarshal([]byte(line), &rec); err != nil {
			continue
		}
		if rec.V != sessionRecordVersion {
			continue
		}
		switch rec.Kind {
		case "session", "meta":
			if rec.ID != "" {
				entry.ID = rec.ID
			}
			if rec.Title != "" {
				entry.Title = rec.Title
			}
			if !rec.UpdatedAt.IsZero() {
				entry.UpdatedAt = rec.UpdatedAt
			}
		case "turn":
			if rec.Answer == "" && rec.Error == "" {
				continue
			}
			skills := rec.Skills
			if len(skills) == 0 && rec.Skill != "" {
				skills = []string{rec.Skill}
			}
			traces := normalizeLegacyTraces(rec.Traces)
			entry.Turns = append(entry.Turns, chatTurn{
				Question:  rec.Question,
				Skills:    skills,
				Answer:    rec.Answer,
				Reasoning: rec.Reasoning,
				Error:     rec.Error,
				Traces:    traces,
			})
		}
	}
	if err := scanner.Err(); err != nil {
		return nil, err
	}
	if len(entry.Turns) == 0 {
		return nil, nil
	}
	entry.Transcript = append([]chatTurn(nil), entry.Turns...)
	if entry.UpdatedAt.IsZero() {
		if info, err := os.Stat(path); err == nil {
			entry.UpdatedAt = info.ModTime().UTC()
		}
	}
	return entry, nil
}

func defaultSessionsRoot() (string, error) {
	if v := os.Getenv("XDG_DATA_HOME"); v != "" {
		return filepath.Join(v, "harness", "sessions"), nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".local", "share", "harness", "sessions"), nil
}
