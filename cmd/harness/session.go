package main

import (
	"bufio"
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
	ID    string `json:"id"`
	Title string `json:"title"`
}

// SessionTurnView is one finished Turn shown after switch or resume.
type SessionTurnView struct {
	Question string             `json:"question"`
	Answer   string             `json:"answer"`
	Traces   []SessionTraceView `json:"traces"`
}

// SessionTraceView is one Tool trace on a finished Turn.
type SessionTraceView struct {
	Command  string `json:"command"`
	Approved bool   `json:"approved"`
	Output   string `json:"output"`
}

type sessionRecord struct {
	V         int          `json:"v"`
	Kind      string       `json:"kind"`
	ID        string       `json:"id,omitempty"`
	Title     string       `json:"title,omitempty"`
	UpdatedAt time.Time    `json:"updated_at,omitempty"`
	Question  string       `json:"question,omitempty"`
	Answer    string       `json:"answer,omitempty"`
	Traces    []shellTrace `json:"traces,omitempty"`
}

type sessionEntry struct {
	ID        string
	Title     string
	UpdatedAt time.Time
	Persisted bool
	Turns     []chatTurn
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
		return SessionInfo{ID: s.sessionID, Title: s.title}, turnViews(s.transcript), nil
	}
	info := s.openWorkspaceLocked(cleaned)
	return info, turnViews(s.transcript), nil
}

func (s *ChatService) openWorkspaceLocked(workspace string) SessionInfo {
	s.workspace = workspace
	s.sessions = map[string]*sessionEntry{}
	s.sessionID = ""
	s.title = ""
	s.transcript = nil

	if s.sessionRoot == "" {
		return s.openNewSessionLocked()
	}
	latest, err := loadLatestSession(s.sessionRoot, workspace)
	if err != nil || latest == nil {
		return s.openNewSessionLocked()
	}
	s.sessions[latest.ID] = latest
	s.sessionID = latest.ID
	s.title = latest.Title
	s.transcript = append([]chatTurn(nil), latest.Turns...)
	return SessionInfo{ID: s.sessionID, Title: s.title}
}

// CreateSession opens a new empty Session for the current Workspace. No file until a Turn finishes.
func (s *ChatService) CreateSession() SessionInfo {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.sessionID != "" {
		if entry := s.sessions[s.sessionID]; entry != nil && !entry.Persisted {
			delete(s.sessions, s.sessionID)
		}
	}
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
		return []SessionInfo{{ID: s.sessionID, Title: s.title}}
	}
	persisted, _ := listPersistedSessions(s.sessionRoot, s.workspace)
	seen := map[string]bool{}
	out := make([]SessionInfo, 0, len(persisted)+len(s.sessions))
	for _, entry := range persisted {
		seen[entry.ID] = true
		title := entry.Title
		if local, ok := s.sessions[entry.ID]; ok && local.Title != "" {
			title = local.Title
		}
		out = append(out, SessionInfo{ID: entry.ID, Title: title})
	}
	for id, entry := range s.sessions {
		if seen[id] {
			continue
		}
		if id != s.sessionID && !entry.Persisted {
			continue
		}
		out = append(out, SessionInfo{ID: id, Title: entry.Title})
	}
	return out
}

// CurrentSession returns the open Session and its finished Turns.
func (s *ChatService) CurrentSession() (SessionInfo, []SessionTurnView) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.sessionID == "" {
		s.openNewSessionLocked()
	}
	return SessionInfo{ID: s.sessionID, Title: s.title}, turnViews(s.transcript)
}

// SwitchSession opens the named Session for the current Workspace and returns its finished Turns.
func (s *ChatService) SwitchSession(id string) ([]SessionTurnView, error) {
	if strings.TrimSpace(id) == "" {
		return nil, errors.New("Session id must not be empty")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if id == s.sessionID {
		return turnViews(s.transcript), nil
	}
	if entry, ok := s.sessions[id]; ok {
		s.sessionID = entry.ID
		s.title = entry.Title
		s.transcript = append([]chatTurn(nil), entry.Turns...)
		return turnViews(s.transcript), nil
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
	s.title = loaded.Title
	s.transcript = append([]chatTurn(nil), loaded.Turns...)
	return turnViews(s.transcript), nil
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
	if id == s.sessionID {
		s.title = title
	}
	if entry.Persisted && s.sessionRoot != "" {
		if err := writeSessionMeta(s.sessionRoot, s.workspace, entry); err != nil {
			return SessionInfo{}, err
		}
	}
	return SessionInfo{ID: entry.ID, Title: entry.Title}, nil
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
		path := sessionPath(s.sessionRoot, s.workspace, id)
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
	entry := &sessionEntry{ID: id}
	s.sessions[id] = entry
	s.sessionID = id
	s.title = ""
	s.transcript = nil
	return SessionInfo{ID: id}
}

func (s *ChatService) persistFinishedTurnLocked(turn chatTurn) {
	if s.sessionRoot == "" || s.sessionID == "" {
		return
	}
	if s.title == "" {
		s.title = turn.Question
	}
	entry := s.sessions[s.sessionID]
	if entry == nil {
		entry = &sessionEntry{ID: s.sessionID}
		s.sessions[s.sessionID] = entry
	}
	entry.Title = s.title
	entry.UpdatedAt = time.Now().UTC()
	entry.Persisted = true
	entry.Turns = append(append([]chatTurn(nil), entry.Turns...), turn)
	_ = appendSessionTurn(s.sessionRoot, s.workspace, entry, turn)
}

func turnViews(turns []chatTurn) []SessionTurnView {
	out := make([]SessionTurnView, 0, len(turns))
	for _, turn := range turns {
		if turn.Answer == "" {
			continue
		}
		traces := make([]SessionTraceView, 0, len(turn.Traces))
		for _, trace := range turn.Traces {
			traces = append(traces, SessionTraceView{
				Command:  trace.Command,
				Approved: trace.Approved,
				Output:   trace.Output,
			})
		}
		out = append(out, SessionTurnView{
			Question: turn.Question,
			Answer:   turn.Answer,
			Traces:   traces,
		})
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
		V:        sessionRecordVersion,
		Kind:     "turn",
		Question: turn.Question,
		Answer:   turn.Answer,
		Traces:   turn.Traces,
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

	entry := &sessionEntry{ID: id, Persisted: true}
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
			if rec.Answer == "" {
				continue
			}
			entry.Turns = append(entry.Turns, chatTurn{
				Question: rec.Question,
				Answer:   rec.Answer,
				Traces:   rec.Traces,
			})
		}
	}
	if err := scanner.Err(); err != nil {
		return nil, err
	}
	if len(entry.Turns) == 0 {
		return nil, nil
	}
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
