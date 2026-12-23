package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"sync"
	"time"
)

const (
	eventAnswerChunk    = "chat:answer-chunk"
	eventReasoningChunk = "chat:reasoning-chunk"
	eventAnswerDone     = "chat:answer-done"
	eventProviderError  = "chat:provider-error"
	eventShellRequest   = "chat:shell-request"
	eventShellChunk     = "chat:shell-chunk"
	eventShellResult    = "chat:shell-result"
	eventSkillTrace     = "chat:skill-trace"

	shellToolName  = "shell"
	skillToolName  = "skill"
	traceKindShell = "shell"
	traceKindSkill = "skill"
	shellRejected  = "The command was rejected."
	shellTimedOut  = "The command timed out."
	shellOutputCap = 32 * 1024
)

var (
	errEmptyAnswer      = errors.New("The answer was empty")
	errMissingWorkspace = errors.New("The Workspace is missing")
)

// chatMessage is one provider message built from this window's transcript.
type chatMessage struct {
	Role             string
	Content          string
	ReasoningContent string
	ToolCallID       string
	ToolCalls        []toolCall
}

type toolCall struct {
	ID      string
	Name    string
	Command string
	Skill   string
}

// toolRequest is the model stream's decoded Tool request; it shares the Tool call field set.
type toolRequest = toolCall

// modelTurn is the outcome of one provider stream: a final answer, or a Tool request.
type modelTurn struct {
	ReasoningContent string
	Tool             *toolRequest
}

// answerChunkEvent is one streamed answer fragment for a Session.
type answerChunkEvent struct {
	SessionID string `json:"sessionId"`
	Chunk     string `json:"chunk"`
}

// reasoningChunkEvent is one streamed reasoning fragment for a Session and Turn step.
type reasoningChunkEvent struct {
	SessionID string `json:"sessionId"`
	Step      int    `json:"step"`
	Chunk     string `json:"chunk"`
}

// answerDoneEvent marks a finished answer stream for a Session.
type answerDoneEvent struct {
	SessionID string `json:"sessionId"`
}

// providerErrorEvent is a provider failure for a Session.
type providerErrorEvent struct {
	SessionID string `json:"sessionId"`
	Error     string `json:"error"`
}

// shellRequestEvent is the pending command the window shows before it runs.
// YOLO marks a request that runs without a decision because YOLO mode is on.
type shellRequestEvent struct {
	SessionID string `json:"sessionId"`
	Command   string `json:"command"`
	YOLO      bool   `json:"yolo,omitempty"`
}

// shellChunkEvent is one fragment of host command output while an approved Tool still runs.
type shellChunkEvent struct {
	SessionID string `json:"sessionId"`
	Command   string `json:"command"`
	Chunk     string `json:"chunk"`
}

// shellResultEvent is the approved or rejected command kept in the transcript.
type shellResultEvent struct {
	SessionID string `json:"sessionId"`
	Command   string `json:"command"`
	Approved  bool   `json:"approved"`
	YOLO      bool   `json:"yolo,omitempty"`
	Output    string `json:"output"`
}

// skillTraceEvent announces a model-invoked Skill so the transcript can show it live.
type skillTraceEvent struct {
	SessionID string `json:"sessionId"`
	Skill     string `json:"skill"`
}

type commandDecision int

const (
	decisionApprove commandDecision = iota
	decisionReject
	decisionYoloApprove
)

// modelStream is the provider boundary the chat handler reads answer text from.
type modelStream interface {
	Stream(ctx context.Context, messages []chatMessage, onChunk func(string) error, onReasoning func(string) error) (modelTurn, error)
}

// chatTurn is one question, its finished Tool traces, and the answer kept for this window.
type chatTurn struct {
	Question  string
	Skills    []string
	Answer    string
	Reasoning string
	Error     string
	Traces    []toolTrace
}

// logError writes failed Turn and command errors to stdout for local diagnosis.
func logError(err error) {
	if err == nil {
		return
	}
	fmt.Fprintf(os.Stdout, "harness: error: %v\n", err)
}

// toolTrace is one shell or skill Tool request kept with a finished turn.
type toolTrace struct {
	Kind             string `json:"kind,omitempty"`
	ID               string `json:"id,omitempty"`
	Command          string `json:"command,omitempty"`
	Approved         bool   `json:"approved,omitempty"`
	YOLO             bool   `json:"yolo,omitempty"`
	Output           string `json:"output,omitempty"`
	Error            string `json:"error,omitempty"`
	Skill            string `json:"skill,omitempty"`
	ReasoningContent string `json:"reasoning_content,omitempty"`
}

// ChatService is the Wails-bound chat service. Tests construct it with a fake model stream.
// Each Session owns its in-flight Turn state so parallel Asks do not share cancel/pending.
type ChatService struct {
	mu             sync.Mutex
	stream         modelStream
	emit           func(name string, data any)
	workspace      string
	yolo           bool
	sessionRoot    string
	sessionID      string
	sessions       map[string]*sessionEntry
	nextTurn       int
	commandTimeout time.Duration
	skillRoots     func(workspace string) []string
	skillsMaxDepth int
}

func newChatService(stream modelStream, emit func(name string, data any)) *ChatService {
	if emit == nil {
		emit = func(string, any) {}
	}
	return &ChatService{stream: stream, emit: emit}
}

// Ask streams the answer for one question through emit.
// A later question includes earlier questions, finished Tool traces, and finished answers from this window.
// A provider failure emits chat:provider-error and keeps earlier turns.
// An empty or whitespace-only finished answer is the same kind of failure.
func (s *ChatService) Ask(question string) error {
	s.mu.Lock()
	s.nextTurn++
	turn := s.nextTurn
	s.mu.Unlock()
	return s.askTurn(question, turn)
}

// AskTurn streams the answer for one numbered window turn.
func (s *ChatService) AskTurn(question string, turn int) error {
	if turn < 1 {
		return errors.New("turn must be positive")
	}
	return s.askTurn(question, turn)
}

// AskQueued streams one answer for queued questions sent as a single request, in order.
func (s *ChatService) AskQueued(questions []string) error {
	s.mu.Lock()
	s.nextTurn++
	turn := s.nextTurn
	s.mu.Unlock()
	return s.AskQueuedTurn(questions, turn)
}

// AskQueuedTurn streams one answer for queued questions on one numbered window turn.
func (s *ChatService) AskQueuedTurn(questions []string, turn int) error {
	if turn < 1 {
		return errors.New("turn must be positive")
	}
	question, err := combinedQuestion(questions)
	if err != nil {
		return err
	}
	return s.askTurn(question, turn)
}

func combinedQuestion(questions []string) (string, error) {
	parts := make([]string, 0, len(questions))
	for _, question := range questions {
		if strings.TrimSpace(question) == "" {
			return "", errors.New("question must not be empty")
		}
		parts = append(parts, question)
	}
	if len(parts) == 0 {
		return "", errors.New("question must not be empty")
	}
	return strings.Join(parts, "\n"), nil
}

func (s *ChatService) askTurn(question string, turn int) error {
	if strings.TrimSpace(question) == "" {
		return errors.New("question must not be empty")
	}
	s.mu.Lock()
	if s.sessionID == "" {
		s.openNewSessionLocked()
	}
	entry := s.sessions[s.sessionID]
	sessionID := entry.ID
	workspace := s.workspace
	if workspace == "" {
		workspace = defaultWorkspace()
	}
	scan := discoverSkills(s.skillRootsLocked(workspace), s.skillMaxDepthLocked())
	skillsByName := scan.byName()
	record := chatTurn{Question: question, Skills: skillCommandNames(question, skillsByName)}
	messages := transcriptMessages(entry.Transcript, skillsByName)
	messages = append(messages, chatMessage{Role: "user", Content: expandSkillCommands(question, skillsByName)})
	entry.Transcript = append(entry.Transcript, record)
	index := len(entry.Transcript) - 1
	ctx, cancel := context.WithCancel(context.Background())
	entry.activeTurn = turn
	entry.askRunning = true
	entry.streamReturned = false
	entry.cancel = cancel
	alreadyCanceled := entry.canceledTurn == turn
	s.mu.Unlock()
	if alreadyCanceled {
		cancel()
	}
	if system := s.systemPrompt(workspace, scan.Skills); system != "" {
		messages = append([]chatMessage{{Role: "system", Content: system}}, messages...)
	}

	var answer strings.Builder
	var answerReasoning string
	var traces []toolTrace
	var err error
	step := 0
	for {
		var outcome modelTurn
		outcome, err = s.stream.Stream(ctx, messages, func(chunk string) error {
			answer.WriteString(chunk)
			s.mu.Lock()
			live := s.sessions[sessionID]
			if live != nil && index < len(live.Transcript) {
				live.Transcript[index].Answer = answer.String()
			}
			s.mu.Unlock()
			s.emit(eventAnswerChunk, answerChunkEvent{SessionID: sessionID, Chunk: chunk})
			return nil
		}, func(chunk string) error {
			s.emit(eventReasoningChunk, reasoningChunkEvent{SessionID: sessionID, Step: step, Chunk: chunk})
			return nil
		})
		if err != nil {
			break
		}
		s.mu.Lock()
		live := s.sessions[sessionID]
		wasCanceled := live != nil && live.canceledTurn == turn
		s.mu.Unlock()
		if wasCanceled {
			break
		}
		if outcome.Tool == nil {
			answerReasoning = outcome.ReasoningContent
			break
		}
		if outcome.Tool.Name == skillToolName {
			callID := outcome.Tool.ID
			if callID == "" {
				callID = "call_skill"
			}
			traces = append(traces, toolTrace{
				Kind:             traceKindSkill,
				ID:               callID,
				Skill:            outcome.Tool.Skill,
				ReasoningContent: outcome.ReasoningContent,
			})
			s.emit(eventSkillTrace, skillTraceEvent{SessionID: sessionID, Skill: outcome.Tool.Skill})
			messages = append(messages,
				chatMessage{Role: "assistant", ReasoningContent: outcome.ReasoningContent, ToolCalls: []toolCall{{
					ID:    callID,
					Name:  skillToolName,
					Skill: outcome.Tool.Skill,
				}}},
				chatMessage{Role: "tool", Content: skillToolResult(outcome.Tool.Skill, skillsByName), ToolCallID: callID},
			)
			continue
		}
		trace, continued, toolErr := s.awaitShell(ctx, sessionID, turn, outcome.Tool)
		if toolErr != nil {
			if trace.Command != "" {
				trace.ReasoningContent = outcome.ReasoningContent
				traces = append(traces, trace)
			}
			err = toolErr
			break
		}
		if !continued {
			break
		}
		trace.ReasoningContent = outcome.ReasoningContent
		traces = append(traces, trace)
		messages = append(messages,
			chatMessage{Role: "assistant", ReasoningContent: outcome.ReasoningContent, ToolCalls: []toolCall{{
				ID:      trace.ID,
				Name:    shellToolName,
				Command: trace.Command,
			}}},
			chatMessage{Role: "tool", Content: trace.Output, ToolCallID: trace.ID},
		)
		step++
	}

	s.mu.Lock()
	live := s.sessions[sessionID]
	wasCanceled := false
	if live != nil {
		live.streamReturned = true
		wasCanceled = live.canceledTurn == turn
		live.cancel = nil
		live.askRunning = false
		live.pending = nil
		live.pendingCommand = ""
		if !wasCanceled {
			if err == nil && strings.TrimSpace(answer.String()) != "" {
				live.Transcript[index].Answer = answer.String()
				live.Transcript[index].Reasoning = answerReasoning
				live.Transcript[index].Error = ""
				live.Transcript[index].Traces = traces
				if persistErr := s.persistFinishedTurnLocked(live, live.Transcript[index]); persistErr != nil {
					err = persistErr
				} else {
					live.finishedTurn = turn
				}
			} else {
				if err == nil {
					err = errEmptyAnswer
				}
				if index < len(live.Transcript) {
					// Save the failed Turn, its failed commands, and the error response.
					live.Transcript[index].Answer = ""
					live.Transcript[index].Reasoning = ""
					live.Transcript[index].Error = err.Error()
					live.Transcript[index].Traces = append([]toolTrace(nil), traces...)
					if persistErr := s.persistFinishedTurnLocked(live, live.Transcript[index]); persistErr != nil {
						logError(persistErr)
					}
				}
			}
		} else if index < len(live.Transcript) {
			// Drop partial text so canceled Turns are not treated as finished.
			live.Transcript[index].Answer = ""
			live.Transcript[index].Reasoning = ""
			live.Transcript[index].Error = ""
			live.Transcript[index].Traces = nil
		}
	}
	s.mu.Unlock()
	cancel()

	if wasCanceled {
		return nil
	}
	if err != nil {
		logError(err)
		s.emit(eventProviderError, providerErrorEvent{SessionID: sessionID, Error: err.Error()})
		return err
	}
	s.emit(eventAnswerDone, answerDoneEvent{SessionID: sessionID})
	return nil
}

// Cancel aborts the open Session's in-flight provider request. A finished turn is left unchanged.
func (s *ChatService) Cancel() {
	s.mu.Lock()
	entry := s.sessions[s.sessionID]
	var turn int
	running := false
	if entry != nil {
		turn = entry.activeTurn
		running = entry.askRunning && !entry.streamReturned
	}
	s.mu.Unlock()
	if running {
		s.CancelTurn(turn)
	}
}

// CancelTurn aborts the numbered Turn on the open Session. It returns false when that turn has already finished.
func (s *ChatService) CancelTurn(turn int) bool {
	if turn < 1 {
		return false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.sessionID == "" {
		s.openNewSessionLocked()
	}
	entry := s.sessions[s.sessionID]
	if entry == nil {
		return false
	}
	if entry.finishedTurn >= turn {
		return false
	}
	if entry.canceledTurn == turn {
		if entry.cancel != nil {
			entry.cancel()
		}
		return true
	}
	if !entry.askRunning && entry.activeTurn == turn {
		return false
	}
	if entry.askRunning && entry.activeTurn == turn && entry.streamReturned {
		return false
	}
	if entry.askRunning && entry.activeTurn != turn {
		return false
	}
	if !entry.askRunning && turn <= entry.activeTurn {
		return false
	}
	entry.canceledTurn = turn
	if entry.cancel != nil && entry.activeTurn == turn {
		entry.cancel()
	}
	return true
}

// SetYOLO turns YOLO mode on or off for the window. Turning it on approves a
// shell Tool request already waiting for a decision; turning it off gates only
// later requests. YOLO mode lives in memory and starts off on every launch.
func (s *ChatService) SetYOLO(enabled bool) {
	s.mu.Lock()
	s.yolo = enabled
	var pending chan commandDecision
	if enabled {
		if entry := s.sessions[s.sessionID]; entry != nil {
			pending = entry.pending
		}
	}
	s.mu.Unlock()
	if pending != nil {
		select {
		case pending <- decisionYoloApprove:
		default:
		}
	}
}

// YOLO reports whether YOLO mode is on for the window.
func (s *ChatService) YOLO() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.yolo
}

// Approve runs the open Session's pending shell command and continues the turn.
func (s *ChatService) Approve() {
	s.decide(decisionApprove)
}

// Reject skips the open Session's pending shell command and continues the turn.
func (s *ChatService) Reject() {
	s.decide(decisionReject)
}

func (s *ChatService) decide(decision commandDecision) {
	s.mu.Lock()
	entry := s.sessions[s.sessionID]
	var pending chan commandDecision
	if entry != nil {
		pending = entry.pending
	}
	s.mu.Unlock()
	if pending == nil {
		return
	}
	select {
	case pending <- decision:
	default:
	}
}

func (s *ChatService) awaitShell(ctx context.Context, sessionID string, turn int, tool *toolRequest) (toolTrace, bool, error) {
	pending := make(chan commandDecision, 1)
	s.mu.Lock()
	entry := s.sessions[sessionID]
	yolo := s.yolo
	if entry != nil && !yolo {
		entry.pending = pending
		entry.pendingCommand = tool.Command
	}
	s.mu.Unlock()
	s.emit(eventShellRequest, shellRequestEvent{SessionID: sessionID, Command: tool.Command, YOLO: yolo})

	var decision commandDecision
	if yolo {
		decision = decisionYoloApprove
	} else {
		select {
		case decision = <-pending:
		case <-ctx.Done():
			s.mu.Lock()
			if entry := s.sessions[sessionID]; entry != nil {
				entry.pending = nil
				entry.pendingCommand = ""
			}
			s.mu.Unlock()
			return toolTrace{}, false, nil
		}
	}

	s.mu.Lock()
	entry = s.sessions[sessionID]
	wasCanceled := false
	if entry != nil {
		entry.pending = nil
		entry.pendingCommand = ""
		wasCanceled = entry.canceledTurn == turn
	}
	s.mu.Unlock()
	if wasCanceled {
		return toolTrace{}, false, nil
	}

	callID := tool.ID
	if callID == "" {
		callID = "call_shell"
	}
	trace := toolTrace{
		Kind:     traceKindShell,
		ID:       callID,
		Command:  tool.Command,
		Approved: decision == decisionApprove || decision == decisionYoloApprove,
		YOLO:     decision == decisionYoloApprove,
		Output:   shellRejected,
	}
	approved := trace.Approved
	if approved {
		workspace := s.shellWorkspace()
		if workspaceMissing(workspace) {
			trace.Output = errMissingWorkspace.Error()
			trace.Error = errMissingWorkspace.Error()
			return trace, false, errMissingWorkspace
		}
		output, runErr := runHostShell(ctx, tool.Command, workspace, s.commandTimeout, func(chunk string) {
			s.emit(eventShellChunk, shellChunkEvent{
				SessionID: sessionID,
				Command:   tool.Command,
				Chunk:     chunk,
			})
		})
		s.mu.Lock()
		entry = s.sessions[sessionID]
		wasCanceled = entry != nil && entry.canceledTurn == turn
		s.mu.Unlock()
		if wasCanceled || ctx.Err() != nil {
			return toolTrace{}, false, nil
		}
		if runErr != nil {
			if cmdErr, ok := runErr.(*shellCommandError); ok {
				trace.Output = cmdErr.Output
				if strings.TrimSpace(trace.Output) == "" {
					trace.Output = cmdErr.Error()
				}
				trace.Error = cmdErr.Error()
				logError(cmdErr)
			} else {
				trace.Output = runErr.Error()
				trace.Error = runErr.Error()
				return trace, false, runErr
			}
		} else {
			trace.Output = output
			if output == shellTimedOut {
				logError(errors.New(shellTimedOut))
			}
		}
	}
	s.mu.Lock()
	entry = s.sessions[sessionID]
	wasCanceled = entry != nil && entry.canceledTurn == turn
	s.mu.Unlock()
	if wasCanceled || ctx.Err() != nil {
		return toolTrace{}, false, nil
	}
	s.emit(eventShellResult, shellResultEvent{
		SessionID: sessionID,
		Command:   tool.Command,
		Approved:  approved,
		YOLO:      trace.YOLO,
		Output:    trace.Output,
	})
	return trace, true, nil
}

func (s *ChatService) shellWorkspace() string {
	if s.workspace != "" {
		return s.workspace
	}
	return defaultWorkspace()
}

// liveTranscript returns the open Session's live Turns (test and switch helpers).
func (s *ChatService) liveTranscript() []chatTurn {
	s.mu.Lock()
	defer s.mu.Unlock()
	entry := s.sessions[s.sessionID]
	if entry == nil {
		return nil
	}
	return append([]chatTurn(nil), entry.Transcript...)
}

func transcriptMessages(turns []chatTurn, skills map[string]skill) []chatMessage {
	messages := make([]chatMessage, 0, len(turns)*2)
	for _, turn := range turns {
		messages = append(messages, chatMessage{Role: "user", Content: expandSkillCommands(turn.Question, skills)})
		for _, trace := range turn.Traces {
			callID := trace.ID
			if trace.Kind == traceKindSkill {
				if callID == "" {
					callID = "call_skill"
				}
				messages = append(messages,
					chatMessage{Role: "assistant", ReasoningContent: trace.ReasoningContent, ToolCalls: []toolCall{{
						ID:    callID,
						Name:  skillToolName,
						Skill: trace.Skill,
					}}},
					chatMessage{Role: "tool", Content: skillReplayResult(trace.Skill, skills), ToolCallID: callID},
				)
				continue
			}
			if callID == "" {
				callID = "call_shell"
			}
			messages = append(messages,
				chatMessage{Role: "assistant", ReasoningContent: trace.ReasoningContent, ToolCalls: []toolCall{{
					ID:      callID,
					Name:    shellToolName,
					Command: trace.Command,
				}}},
				chatMessage{Role: "tool", Content: trace.Output, ToolCallID: callID},
			)
		}
		if turn.Answer != "" {
			messages = append(messages, chatMessage{Role: "assistant", Content: turn.Answer, ReasoningContent: turn.Reasoning})
		}
	}
	return messages
}
