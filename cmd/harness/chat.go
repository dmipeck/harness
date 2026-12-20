package main

import (
	"context"
	"errors"
	"strings"
)

const (
	eventAnswerChunk = "chat:answer-chunk"
	eventAnswerDone  = "chat:answer-done"
)

// modelStream is the provider boundary the chat handler reads answer text from.
type modelStream interface {
	Stream(ctx context.Context, question string, onChunk func(string) error) error
}

// ChatService is the Wails-bound chat service. Tests construct it with a fake model stream.
type ChatService struct {
	stream modelStream
	emit   func(name string, data any)
}

func newChatService(stream modelStream, emit func(name string, data any)) *ChatService {
	if emit == nil {
		emit = func(string, any) {}
	}
	return &ChatService{stream: stream, emit: emit}
}

// Ask streams the answer for one question through emit.
func (s *ChatService) Ask(question string) error {
	if strings.TrimSpace(question) == "" {
		return errors.New("question must not be empty")
	}
	err := s.stream.Stream(context.Background(), question, func(chunk string) error {
		s.emit(eventAnswerChunk, chunk)
		return nil
	})
	if err != nil {
		return err
	}
	s.emit(eventAnswerDone, nil)
	return nil
}
