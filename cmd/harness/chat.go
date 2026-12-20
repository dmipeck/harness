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
// A later question includes earlier questions and finished answers from this window.
// A provider failure emits chat:provider-error and keeps earlier turns.
func (s *ChatService) Ask(question string) error {
	if strings.TrimSpace(question) == "" {
		return errors.New("question must not be empty")
	}
	messages := transcriptMessages(s.transcript)
	messages = append(messages, chatMessage{Role: "user", Content: question})
	s.transcript = append(s.transcript, chatTurn{Question: question})
	index := len(s.transcript) - 1
	var answer strings.Builder
	err := s.stream.Stream(context.Background(), messages, func(chunk string) error {
		answer.WriteString(chunk)
		s.emit(eventAnswerChunk, chunk)
		return nil
	})
	if err != nil {
		s.emit(eventProviderError, err.Error())
		return err
	}
	s.transcript[index].Answer = answer.String()
	s.emit(eventAnswerDone, nil)
	return nil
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
