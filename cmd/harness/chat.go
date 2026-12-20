package main

import (
	"context"
	"errors"
	"strings"
)

const (
	eventAnswerChunk   = "chat:answer-chunk"
	eventAnswerDone    = "chat:answer-done"
	eventProviderError = "chat:provider-error"
)

// modelStream is the provider boundary the chat handler reads answer text from.
type modelStream interface {
	Stream(ctx context.Context, question string, onChunk func(string) error) error
}

// chatTurn is one question and the answer text kept for this window.
type chatTurn struct {
	Question string
	Answer   string
}

// ChatService is the Wails-bound chat service. Tests construct it with a fake model stream.
type ChatService struct {
	stream     modelStream
	emit       func(name string, data any)
	transcript []chatTurn
}

func newChatService(stream modelStream, emit func(name string, data any)) *ChatService {
	if emit == nil {
		emit = func(string, any) {}
	}
	return &ChatService{stream: stream, emit: emit}
}

// Ask streams the answer for one question through emit.
// A provider failure emits chat:provider-error and keeps earlier turns.
func (s *ChatService) Ask(question string) error {
	if strings.TrimSpace(question) == "" {
		return errors.New("question must not be empty")
	}
	s.transcript = append(s.transcript, chatTurn{Question: question})
	index := len(s.transcript) - 1
	err := s.stream.Stream(context.Background(), question, func(chunk string) error {
		s.transcript[index].Answer += chunk
		s.emit(eventAnswerChunk, chunk)
		return nil
	})
	if err != nil {
		s.emit(eventProviderError, err.Error())
		return err
	}
	s.emit(eventAnswerDone, nil)
	return nil
}
