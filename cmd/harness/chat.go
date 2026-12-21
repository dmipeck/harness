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
	mu         sync.Mutex
	stream     modelStream
	emit       func(name string, data any)
	transcript []chatTurn
	cancel     context.CancelFunc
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
func (s *ChatService) Ask(question string) error {
	if strings.TrimSpace(question) == "" {
		return errors.New("question must not be empty")
	}
	s.mu.Lock()
	messages := transcriptMessages(s.transcript)
	messages = append(messages, chatMessage{Role: "user", Content: question})
	s.transcript = append(s.transcript, chatTurn{Question: question})
	index := len(s.transcript) - 1
	ctx, cancel := context.WithCancel(context.Background())
	s.cancel = cancel
	s.mu.Unlock()

	var answer strings.Builder
	err := s.stream.Stream(ctx, messages, func(chunk string) error {
		answer.WriteString(chunk)
		s.emit(eventAnswerChunk, chunk)
		return nil
	})

	s.mu.Lock()
	wasCanceled := ctx.Err() != nil
	s.cancel = nil
	s.mu.Unlock()
	cancel()

	if err != nil {
		if wasCanceled {
			return nil
		}
		s.emit(eventProviderError, err.Error())
		return err
	}
	s.mu.Lock()
	s.transcript[index].Answer = answer.String()
	s.mu.Unlock()
	s.emit(eventAnswerDone, nil)
	return nil
}

// Cancel aborts the in-flight provider request. A finished turn is left unchanged.
func (s *ChatService) Cancel() {
	s.mu.Lock()
	cancel := s.cancel
	s.mu.Unlock()
	if cancel != nil {
		cancel()
	}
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
