package main

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestAskRejectsEmptyQuestion(t *testing.T) {
	stream := &fakeModelStream{chunks: []string{"Hello"}}
	handler := newChatService(stream, func(string, any) {})
	if err := handler.Ask("   "); err == nil {
		t.Fatal("expected empty question to be rejected")
	}
}

func TestAskProviderFailureKeepsEarlierTurns(t *testing.T) {
	stream := &sequencedModelStream{
		steps: []fakeStreamStep{
			{chunks: []string{"Four"}},
			{err: errors.New("provider unavailable")},
		},
	}
	var providerError string
	handler := newChatService(stream, func(name string, data any) {
		if name != eventProviderError {
			return
		}
		text, ok := data.(string)
		if !ok {
			t.Fatalf("provider error data type %T, want string", data)
		}
		providerError = text
	})

	if err := handler.Ask("What is two plus two?"); err != nil {
		t.Fatal(err)
	}
	if err := handler.Ask("What is three plus three?"); err == nil {
		t.Fatal("expected provider failure")
	}
	if !strings.Contains(providerError, "provider unavailable") {
		t.Fatalf("provider error event = %q, want provider unavailable", providerError)
	}
	if len(handler.transcript) == 0 {
		t.Fatal("expected earlier turns to stay in the transcript")
	}
	if handler.transcript[0].Question != "What is two plus two?" || handler.transcript[0].Answer != "Four" {
		t.Fatalf("earlier turn = %#v, want question and answer preserved", handler.transcript[0])
	}
}

func TestAskSucceedsAfterProviderFailure(t *testing.T) {
	stream := &sequencedModelStream{
		steps: []fakeStreamStep{
			{chunks: []string{"Four"}},
			{err: errors.New("provider unavailable")},
			{chunks: []string{"Six"}},
		},
	}
	var chunks []string
	handler := newChatService(stream, func(name string, data any) {
		if name != eventAnswerChunk {
			return
		}
		chunks = append(chunks, data.(string))
	})

	if err := handler.Ask("What is two plus two?"); err != nil {
		t.Fatal(err)
	}
	if err := handler.Ask("What is three plus three?"); err == nil {
		t.Fatal("expected provider failure")
	}
	chunks = nil
	if err := handler.Ask("What is two plus four?"); err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(chunks, ""); got != "Six" {
		t.Fatalf("retry answer = %q, want Six", got)
	}
	if len(stream.requests) != 3 {
		t.Fatalf("provider requests = %d, want 3", len(stream.requests))
	}
	retry := stream.requests[2]
	if len(retry) != 3 {
		t.Fatalf("retry provider request messages = %d, want 3: %#v", len(retry), retry)
	}
	if retry[0].Role != "user" || retry[0].Content != "What is two plus two?" {
		t.Errorf("earlier question after failure = %#v, want user %q", retry[0], "What is two plus two?")
	}
	if retry[1].Role != "assistant" || retry[1].Content != "Four" {
		t.Errorf("earlier answer after failure = %#v, want assistant %q", retry[1], "Four")
	}
	if retry[2].Role != "user" || retry[2].Content != "What is two plus four?" {
		t.Errorf("retry question = %#v, want user %q", retry[2], "What is two plus four?")
	}
	if len(handler.transcript) < 1 || handler.transcript[0].Question != "What is two plus two?" || handler.transcript[0].Answer != "Four" {
		t.Fatalf("earlier turn lost after retry: %#v", handler.transcript)
	}
	last := handler.transcript[len(handler.transcript)-1]
	if last.Question != "What is two plus four?" || last.Answer != "Six" {
		t.Fatalf("retry turn = %#v, want question and answer Six", last)
	}
}

func TestAskMidStreamFailureOmitsUnfinishedAnswerFromNextRequest(t *testing.T) {
	stream := &sequencedModelStream{
		steps: []fakeStreamStep{
			{chunks: []string{"Four"}},
			{chunks: []string{"Si", "x"}, err: errors.New("provider unavailable")},
			{chunks: []string{"Eight"}},
		},
	}
	var chunks []string
	handler := newChatService(stream, func(name string, data any) {
		if name != eventAnswerChunk {
			return
		}
		chunks = append(chunks, data.(string))
	})

	if err := handler.Ask("What is two plus two?"); err != nil {
		t.Fatal(err)
	}
	chunks = nil
	if err := handler.Ask("What is three plus three?"); err == nil {
		t.Fatal("expected mid-stream provider failure")
	}
	if got := strings.Join(chunks, ""); got != "Six" {
		t.Fatalf("partial streamed answer = %q, want Six", got)
	}
	if err := handler.Ask("What is four plus four?"); err != nil {
		t.Fatal(err)
	}
	if len(stream.requests) != 3 {
		t.Fatalf("provider requests = %d, want 3", len(stream.requests))
	}
	next := stream.requests[2]
	if len(next) != 3 {
		t.Fatalf("next provider request messages = %d, want 3: %#v", len(next), next)
	}
	if next[0].Role != "user" || next[0].Content != "What is two plus two?" {
		t.Errorf("earlier finished question = %#v, want user %q", next[0], "What is two plus two?")
	}
	if next[1].Role != "assistant" || next[1].Content != "Four" {
		t.Errorf("earlier finished answer = %#v, want assistant %q", next[1], "Four")
	}
	if next[2].Role != "user" || next[2].Content != "What is four plus four?" {
		t.Errorf("next question = %#v, want user %q", next[2], "What is four plus four?")
	}
}

func TestAskStreamsFakeAnswer(t *testing.T) {
	var chunks []string
	handler := newChatService(&fakeModelStream{chunks: []string{"Hel", "lo"}}, func(name string, data any) {
		if name != eventAnswerChunk {
			return
		}
		text, ok := data.(string)
		if !ok {
			t.Fatalf("chunk data type %T, want string", data)
		}
		chunks = append(chunks, text)
	})

	if err := handler.Ask("What is two plus two?"); err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(chunks, ""); got != "Hello" {
		t.Fatalf("streamed answer = %q, want Hello", got)
	}
}

func TestAskIncludesEarlierQuestionAndAnswerOnSecondQuestion(t *testing.T) {
	stream := &fakeModelStream{chunks: []string{"Hello"}}
	handler := newChatService(stream, func(string, any) {})

	if err := handler.Ask("What is two plus two?"); err != nil {
		t.Fatal(err)
	}
	stream.chunks = []string{"Four"}
	if err := handler.Ask("And three plus three?"); err != nil {
		t.Fatal(err)
	}
	if len(stream.requests) != 2 {
		t.Fatalf("provider requests = %d, want 2", len(stream.requests))
	}
	second := stream.requests[1]
	if len(second) != 3 {
		t.Fatalf("second provider request messages = %d, want 3: %#v", len(second), second)
	}
	if second[0].Role != "user" || second[0].Content != "What is two plus two?" {
		t.Errorf("earlier question = %#v, want user %q", second[0], "What is two plus two?")
	}
	if second[1].Role != "assistant" || second[1].Content != "Hello" {
		t.Errorf("earlier answer = %#v, want assistant %q", second[1], "Hello")
	}
	if second[2].Role != "user" || second[2].Content != "And three plus three?" {
		t.Errorf("later question = %#v, want user %q", second[2], "And three plus three?")
	}
}

func TestAskStreamsOpenAICompatibleAnswer(t *testing.T) {
	var gotAuth, gotModel, gotQuestion string
	var gotStream bool
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/chat/completions" {
			t.Errorf("path = %q, want /v1/chat/completions", r.URL.Path)
		}
		gotAuth = r.Header.Get("Authorization")
		body, err := io.ReadAll(r.Body)
		if err != nil {
			t.Errorf("read body: %v", err)
			return
		}
		var req struct {
			Model    string `json:"model"`
			Stream   bool   `json:"stream"`
			Messages []struct {
				Role    string `json:"role"`
				Content string `json:"content"`
			} `json:"messages"`
		}
		if err := json.Unmarshal(body, &req); err != nil {
			t.Errorf("decode request: %v", err)
			return
		}
		gotModel = req.Model
		gotStream = req.Stream
		if len(req.Messages) > 0 {
			gotQuestion = req.Messages[len(req.Messages)-1].Content
		}

		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = io.WriteString(w, "data: {\"choices\":[{\"delta\":{\"content\":\"Hel\"}}]}\n\n")
		_, _ = io.WriteString(w, "data: {\"choices\":[{\"delta\":{\"content\":\"lo\"}}]}\n\n")
		_, _ = io.WriteString(w, "data: [DONE]\n\n")
	}))
	t.Cleanup(server.Close)

	var chunks []string
	client := newOpenAIStream(server.URL+"/v1", "test-model", "test-key")
	handler := newChatService(client, func(name string, data any) {
		if name != eventAnswerChunk {
			return
		}
		chunks = append(chunks, data.(string))
	})
	if err := handler.Ask("What is two plus two?"); err != nil {
		t.Fatal(err)
	}
	if gotAuth != "Bearer test-key" {
		t.Errorf("Authorization = %q, want Bearer test-key", gotAuth)
	}
	if gotModel != "test-model" {
		t.Errorf("model = %q, want test-model", gotModel)
	}
	if !gotStream {
		t.Error("request stream = false, want true")
	}
	if gotQuestion != "What is two plus two?" {
		t.Errorf("question = %q, want What is two plus two?", gotQuestion)
	}
	if got := strings.Join(chunks, ""); got != "Hello" {
		t.Fatalf("streamed answer = %q, want Hello", got)
	}
}

func TestAskSendsEarlierTurnsOnSecondOpenAIRequest(t *testing.T) {
	var requests [][]struct {
		Role    string `json:"role"`
		Content string `json:"content"`
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(r.Body)
		if err != nil {
			t.Errorf("read body: %v", err)
			return
		}
		var req struct {
			Messages []struct {
				Role    string `json:"role"`
				Content string `json:"content"`
			} `json:"messages"`
		}
		if err := json.Unmarshal(body, &req); err != nil {
			t.Errorf("decode request: %v", err)
			return
		}
		requests = append(requests, req.Messages)
		answer := "Hello"
		if len(requests) == 2 {
			answer = "Four"
		}
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = io.WriteString(w, "data: {\"choices\":[{\"delta\":{\"content\":\""+answer+"\"}}]}\n\n")
		_, _ = io.WriteString(w, "data: [DONE]\n\n")
	}))
	t.Cleanup(server.Close)

	handler := newChatService(newOpenAIStream(server.URL+"/v1", "test-model", "test-key"), func(string, any) {})
	if err := handler.Ask("What is two plus two?"); err != nil {
		t.Fatal(err)
	}
	if err := handler.Ask("And three plus three?"); err != nil {
		t.Fatal(err)
	}
	if len(requests) != 2 {
		t.Fatalf("provider requests = %d, want 2", len(requests))
	}
	second := requests[1]
	if len(second) != 3 {
		t.Fatalf("second provider request messages = %d, want 3: %#v", len(second), second)
	}
	if second[0].Role != "user" || second[0].Content != "What is two plus two?" {
		t.Errorf("earlier question = %#v, want user %q", second[0], "What is two plus two?")
	}
	if second[1].Role != "assistant" || second[1].Content != "Hello" {
		t.Errorf("earlier answer = %#v, want assistant %q", second[1], "Hello")
	}
	if second[2].Role != "user" || second[2].Content != "And three plus three?" {
		t.Errorf("later question = %#v, want user %q", second[2], "And three plus three?")
	}
}

type fakeModelStream struct {
	chunks   []string
	requests [][]chatMessage
}

func (f *fakeModelStream) Stream(_ context.Context, messages []chatMessage, onChunk func(string) error) error {
	copied := append([]chatMessage(nil), messages...)
	f.requests = append(f.requests, copied)
	for _, chunk := range f.chunks {
		if err := onChunk(chunk); err != nil {
			return err
		}
	}
	return nil
}

type fakeStreamStep struct {
	chunks []string
	err    error
}

type sequencedModelStream struct {
	steps    []fakeStreamStep
	next     int
	requests [][]chatMessage
}

func (s *sequencedModelStream) Stream(_ context.Context, messages []chatMessage, onChunk func(string) error) error {
	copied := append([]chatMessage(nil), messages...)
	s.requests = append(s.requests, copied)
	if s.next >= len(s.steps) {
		return errors.New("unexpected extra provider call")
	}
	step := s.steps[s.next]
	s.next++
	for _, chunk := range step.chunks {
		if err := onChunk(chunk); err != nil {
			return err
		}
	}
	return step.err
}
