package main

import (
	"context"
	"errors"
	"strings"
	"sync"
	"time"
)

const (
	eventAnswerChunk   = "chat:answer-chunk"
	eventAnswerDone    = "chat:answer-done"
	eventProviderError = "chat:provider-error"
	eventShellRequest  = "chat:shell-request"
	eventShellResult   = "chat:shell-result"

	shellToolName  = "shell"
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
	Role       string
	Content    string
	ToolCallID string
	ToolCalls  []toolCall
}

type toolCall struct {
	ID      string
	Name    string
	Command string
}

type toolRequest struct {
	ID      string
	Name    string
	Command string
}

// modelTurn is the outcome of one provider stream: a final answer, or a Tool request.
type modelTurn struct {
	Tool *toolRequest
}

// shellRequestEvent is the pending command the window shows before it runs.
type shellRequestEvent struct {
	Command string `json:"command"`
}

// shellResultEvent is the approved or rejected command kept in the transcript.
type shellResultEvent struct {
	Command  string `json:"command"`
	Approved bool   `json:"approved"`
	Output   string `json:"output"`
}

type commandDecision int

const (
	decisionApprove commandDecision = iota
	decisionReject
)

// modelStream is the provider boundary the chat handler reads answer text from.
type modelStream interface {
	Stream(ctx context.Context, messages []chatMessage, onChunk func(string) error) (modelTurn, error)
}

// chatTurn is one question, its finished Tool traces, and the answer kept for this window.
type chatTurn struct {
	Question string
	Answer   string
	Traces   []shellTrace
}

// shellTrace is one approved or rejected command kept with a finished turn.
type shellTrace struct {
	ID       string
	Command  string
	Approved bool
	Output   string
}

// ChatService is the Wails-bound chat service. Tests construct it with a fake model stream.
type ChatService struct {
	mu             sync.Mutex
	stream         modelStream
	emit           func(name string, data any)
	workspace      string
	sessionRoot    string
	sessionID      string
	title          string
	sessions       map[string]*sessionEntry
	transcript     []chatTurn
	cancel         context.CancelFunc
	nextTurn       int
	activeTurn     int
	canceledTurn   int
	finishedTurn   int
	askRunning     bool
	streamReturned bool
	pending        chan commandDecision
	commandTimeout time.Duration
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
	messages := transcriptMessages(s.transcript)
	messages = append(messages, chatMessage{Role: "user", Content: question})
	s.transcript = append(s.transcript, chatTurn{Question: question})
	index := len(s.transcript) - 1
	ctx, cancel := context.WithCancel(context.Background())
	s.activeTurn = turn
	s.askRunning = true
	s.streamReturned = false
	s.cancel = cancel
	alreadyCanceled := s.canceledTurn == turn
	s.mu.Unlock()
	if alreadyCanceled {
		cancel()
	}

	var answer strings.Builder
	var traces []shellTrace
	var err error
	for {
		var outcome modelTurn
		outcome, err = s.stream.Stream(ctx, messages, func(chunk string) error {
			answer.WriteString(chunk)
			s.emit(eventAnswerChunk, chunk)
			return nil
		})
		if err != nil {
			break
		}
		s.mu.Lock()
		wasCanceled := s.canceledTurn == turn
		s.mu.Unlock()
		if wasCanceled {
			break
		}
		if outcome.Tool == nil {
			break
		}
		trace, continued, toolErr := s.awaitShell(ctx, turn, outcome.Tool)
		if toolErr != nil {
			err = toolErr
			break
		}
		if !continued {
			break
		}
		traces = append(traces, trace)
		messages = append(messages,
			chatMessage{Role: "assistant", ToolCalls: []toolCall{{
				ID:      trace.ID,
				Name:    shellToolName,
				Command: trace.Command,
			}}},
			chatMessage{Role: "tool", Content: trace.Output, ToolCallID: trace.ID},
		)
	}

	s.mu.Lock()
	s.streamReturned = true
	wasCanceled := s.canceledTurn == turn
	s.cancel = nil
	s.askRunning = false
	s.pending = nil
	if !wasCanceled && err == nil {
		if strings.TrimSpace(answer.String()) == "" {
			err = errEmptyAnswer
		} else {
			s.transcript[index].Answer = answer.String()
			s.transcript[index].Traces = traces
			s.finishedTurn = turn
			s.persistFinishedTurnLocked(s.transcript[index])
		}
	}
	s.mu.Unlock()
	cancel()

	if wasCanceled {
		return nil
	}
	if err != nil {
		s.emit(eventProviderError, err.Error())
		return err
	}
	s.emit(eventAnswerDone, nil)
	return nil
}

// Cancel aborts the in-flight provider request. A finished turn is left unchanged.
func (s *ChatService) Cancel() {
	s.mu.Lock()
	turn := s.activeTurn
	running := s.askRunning && !s.streamReturned
	s.mu.Unlock()
	if running {
		s.CancelTurn(turn)
	}
}

// CancelTurn aborts the numbered window turn. It returns false when that turn has already finished.
func (s *ChatService) CancelTurn(turn int) bool {
	if turn < 1 {
		return false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.finishedTurn >= turn {
		return false
	}
	if s.canceledTurn == turn {
		if s.cancel != nil {
			s.cancel()
		}
		return true
	}
	if !s.askRunning && s.activeTurn == turn {
		return false
	}
	if s.askRunning && s.activeTurn == turn && s.streamReturned {
		return false
	}
	if s.askRunning && s.activeTurn != turn {
		return false
	}
	if !s.askRunning && turn <= s.activeTurn {
		return false
	}
	s.canceledTurn = turn
	if s.cancel != nil && s.activeTurn == turn {
		s.cancel()
	}
	return true
}

// Approve runs the pending shell command and continues the turn.
func (s *ChatService) Approve() {
	s.decide(decisionApprove)
}

// Reject skips the pending shell command and continues the turn.
func (s *ChatService) Reject() {
	s.decide(decisionReject)
}

func (s *ChatService) decide(decision commandDecision) {
	s.mu.Lock()
	pending := s.pending
	s.mu.Unlock()
	if pending == nil {
		return
	}
	select {
	case pending <- decision:
	default:
	}
}

func (s *ChatService) awaitShell(ctx context.Context, turn int, tool *toolRequest) (shellTrace, bool, error) {
	pending := make(chan commandDecision, 1)
	s.mu.Lock()
	s.pending = pending
	s.mu.Unlock()
	s.emit(eventShellRequest, shellRequestEvent{Command: tool.Command})

	var decision commandDecision
	select {
	case decision = <-pending:
	case <-ctx.Done():
		s.mu.Lock()
		s.pending = nil
		s.mu.Unlock()
		return shellTrace{}, false, nil
	}

	s.mu.Lock()
	s.pending = nil
	wasCanceled := s.canceledTurn == turn
	s.mu.Unlock()
	if wasCanceled {
		return shellTrace{}, false, nil
	}

	approved := decision == decisionApprove
	output := shellRejected
	if approved {
		workspace := s.shellWorkspace()
		if workspaceMissing(workspace) {
			return shellTrace{}, false, errMissingWorkspace
		}
		var err error
		output, err = runHostShell(ctx, tool.Command, workspace, s.commandTimeout)
		if err != nil {
			return shellTrace{}, false, err
		}
	}
	s.mu.Lock()
	wasCanceled = s.canceledTurn == turn
	s.mu.Unlock()
	if wasCanceled || ctx.Err() != nil {
		return shellTrace{}, false, nil
	}
	s.emit(eventShellResult, shellResultEvent{
		Command:  tool.Command,
		Approved: approved,
		Output:   output,
	})
	callID := tool.ID
	if callID == "" {
		callID = "call_shell"
	}
	return shellTrace{
		ID:       callID,
		Command:  tool.Command,
		Approved: approved,
		Output:   output,
	}, true, nil
}

func (s *ChatService) shellWorkspace() string {
	if s.workspace != "" {
		return s.workspace
	}
	return defaultWorkspace()
}

func transcriptMessages(turns []chatTurn) []chatMessage {
	messages := make([]chatMessage, 0, len(turns)*2)
	for _, turn := range turns {
		if turn.Answer == "" {
			continue
		}
		messages = append(messages, chatMessage{Role: "user", Content: turn.Question})
		for _, trace := range turn.Traces {
			callID := trace.ID
			if callID == "" {
				callID = "call_shell"
			}
			messages = append(messages,
				chatMessage{Role: "assistant", ToolCalls: []toolCall{{
					ID:      callID,
					Name:    shellToolName,
					Command: trace.Command,
				}}},
				chatMessage{Role: "tool", Content: trace.Output, ToolCallID: callID},
			)
		}
		messages = append(messages, chatMessage{Role: "assistant", Content: turn.Answer})
	}
	return messages
}
