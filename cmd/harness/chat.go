package main

import (
	"context"
	"errors"
	"strings"
	"sync"
)

const (
	eventAnswerChunk   = "chat:answer-chunk"
	eventAnswerDone    = "chat:answer-done"
	eventProviderError = "chat:provider-error"
)

var errEmptyAnswer = errors.New("The answer was empty")

// chatMessage is one provider message built from this window's transcript.
type chatMessage struct {
	Role    string
	Content string
}

// modelStream is the provider boundary the chat handler reads answer text from.
type modelStream interface {
	Stream(ctx context.Context, messages []chatMessage, onChunk func(string) error) error
}

// chatTurn is one question and the answer text kept for this window.
type chatTurn struct {
	Question string
	Answer   string
}

// ChatService is the Wails-bound chat service. Tests construct it with a fake model stream.
type ChatService struct {
	mu             sync.Mutex
	stream         modelStream
	emit           func(name string, data any)
	transcript     []chatTurn
	cancel         context.CancelFunc
	nextTurn       int
	activeTurn     int
	canceledTurn   int
	finishedTurn   int
	askRunning     bool
	streamReturned bool
}

func newChatService(stream modelStream, emit func(name string, data any)) *ChatService {
	if emit == nil {
		emit = func(string, any) {}
	}
	return &ChatService{stream: stream, emit: emit}
}

// Ask streams the answer for one question through emit.
// A later question includes earlier questions and finished answers from this window.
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
	err := s.stream.Stream(ctx, messages, func(chunk string) error {
		answer.WriteString(chunk)
		s.emit(eventAnswerChunk, chunk)
		return nil
	})

	s.mu.Lock()
	s.streamReturned = true
	wasCanceled := s.canceledTurn == turn
	s.cancel = nil
	s.askRunning = false
	if !wasCanceled && err == nil {
		if strings.TrimSpace(answer.String()) == "" {
			err = errEmptyAnswer
		} else {
			s.transcript[index].Answer = answer.String()
			s.finishedTurn = turn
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

func transcriptMessages(turns []chatTurn) []chatMessage {
	messages := make([]chatMessage, 0, len(turns)*2)
	for _, turn := range turns {
		if turn.Answer == "" {
			continue
		}
		messages = append(messages,
			chatMessage{Role: "user", Content: turn.Question},
			chatMessage{Role: "assistant", Content: turn.Answer},
		)
	}
	return messages
}
