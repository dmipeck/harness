package main

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestCancelAbortsInFlightProviderRequest(t *testing.T) {
	stream := newCancelableModelStream()
	handler := newChatService(stream, func(string, any) {})

	done := make(chan error, 1)
	go func() {
		done <- handler.Ask("What is two plus two?")
	}()

	waitForStreamStart(t, stream.started)

	handler.Cancel()
	waitForAsk(t, done)

	if !stream.aborted() {
		t.Fatal("expected cancel to abort the in-flight provider request")
	}
}

func TestCancelOmitsCanceledTurnFromNextRequest(t *testing.T) {
	stream := newCancelThenAnswerStream(nil, []string{"Six"})
	handler := newChatService(stream, func(string, any) {})

	done := make(chan error, 1)
	go func() {
		done <- handler.Ask("What is two plus two?")
	}()
	waitForStreamStart(t, stream.started)
	handler.Cancel()
	waitForAsk(t, done)

	if err := handler.Ask("What is three plus three?"); err != nil {
		t.Fatal(err)
	}
	if len(stream.requests) != 2 {
		t.Fatalf("provider requests = %d, want 2", len(stream.requests))
	}
	assertTurnMessages(t, stream.requests[1],
		chatMessage{Role: "user", Content: "What is three plus three?"},
	)
}

func TestCancelAfterPartialTextOmitsCanceledTurnFromNextRequest(t *testing.T) {
	stream := newCancelThenAnswerStream([]string{"Fo", "ur"}, []string{"Six"})
	var chunks []string
	handler := newChatService(stream, func(name string, data any) {
		if name != eventAnswerChunk {
			return
		}
		chunks = append(chunks, data.(string))
	})

	done := make(chan error, 1)
	go func() {
		done <- handler.Ask("What is two plus two?")
	}()
	waitForStreamStart(t, stream.started)
	if got := strings.Join(chunks, ""); got != "Four" {
		t.Fatalf("partial streamed answer = %q, want Four", got)
	}
	handler.Cancel()
	waitForAsk(t, done)

	if err := handler.Ask("What is three plus three?"); err != nil {
		t.Fatal(err)
	}
	if len(stream.requests) != 2 {
		t.Fatalf("provider requests = %d, want 2", len(stream.requests))
	}
	assertTurnMessages(t, stream.requests[1],
		chatMessage{Role: "user", Content: "What is three plus three?"},
	)
}

func TestCancelKeepsEarlierFinishedTurnOnNextRequest(t *testing.T) {
	stream := &sequencedCancelStream{
		steps: []sequencedCancelStep{
			{chunks: []string{"Four"}},
			{chunks: []string{"Si"}, waitForCancel: true},
			{chunks: []string{"Eight"}},
		},
	}
	handler := newChatService(stream, func(string, any) {})
	stream.started = make(chan struct{})

	if err := handler.Ask("What is two plus two?"); err != nil {
		t.Fatal(err)
	}

	done := make(chan error, 1)
	go func() {
		done <- handler.Ask("What is three plus three?")
	}()
	waitForStreamStart(t, stream.started)
	handler.Cancel()
	waitForAsk(t, done)

	if err := handler.Ask("What is four plus four?"); err != nil {
		t.Fatal(err)
	}
	if len(stream.requests) != 3 {
		t.Fatalf("provider requests = %d, want 3", len(stream.requests))
	}
	assertTurnMessages(t, stream.requests[2],
		chatMessage{Role: "user", Content: "What is two plus two?"},
		chatMessage{Role: "assistant", Content: "Four"},
		chatMessage{Role: "user", Content: "What is four plus four?"},
	)
}

func TestCancelAfterFinishedAnswerDoesNothing(t *testing.T) {
	stream := &fakeModelStream{chunks: []string{"Four"}}
	handler := newChatService(stream, func(string, any) {})

	if err := handler.Ask("What is two plus two?"); err != nil {
		t.Fatal(err)
	}
	handler.Cancel()
	stream.chunks = []string{"Six"}
	if err := handler.Ask("What is three plus three?"); err != nil {
		t.Fatal(err)
	}
	if len(stream.requests) != 2 {
		t.Fatalf("provider requests = %d, want 2", len(stream.requests))
	}
	assertTurnMessages(t, stream.requests[1],
		chatMessage{Role: "user", Content: "What is two plus two?"},
		chatMessage{Role: "assistant", Content: "Four"},
		chatMessage{Role: "user", Content: "What is three plus three?"},
	)
}

func TestCancelDoesNotEmitProviderError(t *testing.T) {
	stream := newCancelableModelStream("Four")
	var providerError string
	handler := newChatService(stream, func(name string, data any) {
		if name != eventProviderError {
			return
		}
		providerError, _ = data.(string)
	})

	done := make(chan error, 1)
	go func() {
		done <- handler.Ask("What is two plus two?")
	}()
	waitForStreamStart(t, stream.started)
	handler.Cancel()
	waitForAsk(t, done)
	if providerError != "" {
		t.Fatalf("provider error after cancel = %q, want none", providerError)
	}
}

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
	assertTurnMessages(t, stream.requests[2],
		chatMessage{Role: "user", Content: "What is two plus two?"},
		chatMessage{Role: "assistant", Content: "Four"},
		chatMessage{Role: "user", Content: "What is two plus four?"},
	)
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
	assertTurnMessages(t, stream.requests[2],
		chatMessage{Role: "user", Content: "What is two plus two?"},
		chatMessage{Role: "assistant", Content: "Four"},
		chatMessage{Role: "user", Content: "What is four plus four?"},
	)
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
	assertTurnMessages(t, stream.requests[1],
		chatMessage{Role: "user", Content: "What is two plus two?"},
		chatMessage{Role: "assistant", Content: "Hello"},
		chatMessage{Role: "user", Content: "And three plus three?"},
	)
}

func TestAskStreamsOpenAICompatibleAnswer(t *testing.T) {
	var gotAuth, gotModel, gotQuestion string
	var gotStream bool
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/chat/completions" {
			t.Errorf("path = %q, want /v1/chat/completions", r.URL.Path)
		}
		gotAuth = r.Header.Get("Authorization")
		req := decodeOpenAIChatRequest(t, r)
		gotModel = req.Model
		gotStream = req.Stream
		if len(req.Messages) > 0 {
			gotQuestion = req.Messages[len(req.Messages)-1].Content
		}
		writeOpenAISSE(w, "Hel", "lo")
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
	var requests [][]openAIChatMessage
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		req := decodeOpenAIChatRequest(t, r)
		requests = append(requests, req.Messages)
		answer := "Hello"
		if len(requests) == 2 {
			answer = "Four"
		}
		writeOpenAISSE(w, answer)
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
	assertTurnMessages(t, chatMessagesFromOpenAI(requests[1]),
		chatMessage{Role: "user", Content: "What is two plus two?"},
		chatMessage{Role: "assistant", Content: "Hello"},
		chatMessage{Role: "user", Content: "And three plus three?"},
	)
}

type openAIChatMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

type openAIChatRequest struct {
	Model    string              `json:"model"`
	Stream   bool                `json:"stream"`
	Messages []openAIChatMessage `json:"messages"`
}

func decodeOpenAIChatRequest(t *testing.T, r *http.Request) openAIChatRequest {
	t.Helper()
	body, err := io.ReadAll(r.Body)
	if err != nil {
		t.Errorf("read body: %v", err)
		return openAIChatRequest{}
	}
	var req openAIChatRequest
	if err := json.Unmarshal(body, &req); err != nil {
		t.Errorf("decode request: %v", err)
	}
	return req
}

func writeOpenAISSE(w http.ResponseWriter, chunks ...string) {
	w.Header().Set("Content-Type", "text/event-stream")
	for _, chunk := range chunks {
		_, _ = io.WriteString(w, "data: {\"choices\":[{\"delta\":{\"content\":\""+chunk+"\"}}]}\n\n")
	}
	_, _ = io.WriteString(w, "data: [DONE]\n\n")
}

func chatMessagesFromOpenAI(messages []openAIChatMessage) []chatMessage {
	out := make([]chatMessage, len(messages))
	for i, message := range messages {
		out[i] = chatMessage{Role: message.Role, Content: message.Content}
	}
	return out
}

func assertTurnMessages(t *testing.T, got []chatMessage, want ...chatMessage) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("provider request messages = %d, want %d: %#v", len(got), len(want), got)
	}
	for i := range want {
		if got[i].Role != want[i].Role || got[i].Content != want[i].Content {
			t.Errorf("message %d = %#v, want %s %q", i, got[i], want[i].Role, want[i].Content)
		}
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

func waitForStreamStart(t *testing.T, started <-chan struct{}) {
	t.Helper()
	select {
	case <-started:
	case <-time.After(2 * time.Second):
		t.Fatal("provider request did not start")
	}
}

func waitForAsk(t *testing.T, done <-chan error) {
	t.Helper()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("Ask after cancel = %v, want no error", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("Ask did not return after cancel")
	}
}

type sequencedCancelStep struct {
	chunks        []string
	waitForCancel bool
}

type sequencedCancelStream struct {
	steps     []sequencedCancelStep
	next      int
	started   chan struct{}
	startOnce sync.Once
	requests  [][]chatMessage
}

func (s *sequencedCancelStream) Stream(ctx context.Context, messages []chatMessage, onChunk func(string) error) error {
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
	if step.waitForCancel {
		s.startOnce.Do(func() { close(s.started) })
		<-ctx.Done()
		return ctx.Err()
	}
	return nil
}

type cancelThenAnswerStream struct {
	started     chan struct{}
	startOnce   sync.Once
	cancelFirst []string
	nextChunks  []string
	calls       int
	requests    [][]chatMessage
}

func newCancelThenAnswerStream(cancelFirst, nextChunks []string) *cancelThenAnswerStream {
	return &cancelThenAnswerStream{
		started:     make(chan struct{}),
		cancelFirst: cancelFirst,
		nextChunks:  nextChunks,
	}
}

func (s *cancelThenAnswerStream) Stream(ctx context.Context, messages []chatMessage, onChunk func(string) error) error {
	copied := append([]chatMessage(nil), messages...)
	s.requests = append(s.requests, copied)
	s.calls++
	if s.calls == 1 {
		for _, chunk := range s.cancelFirst {
			if err := onChunk(chunk); err != nil {
				return err
			}
		}
		s.startOnce.Do(func() { close(s.started) })
		<-ctx.Done()
		return ctx.Err()
	}
	for _, chunk := range s.nextChunks {
		if err := onChunk(chunk); err != nil {
			return err
		}
	}
	return nil
}

type cancelableModelStream struct {
	started   chan struct{}
	startOnce sync.Once
	mu        sync.Mutex
	canceled  bool
	chunks    []string
	requests  [][]chatMessage
}

func newCancelableModelStream(chunks ...string) *cancelableModelStream {
	return &cancelableModelStream{
		started: make(chan struct{}),
		chunks:  chunks,
	}
}

func (s *cancelableModelStream) aborted() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.canceled
}

func (s *cancelableModelStream) Stream(ctx context.Context, messages []chatMessage, onChunk func(string) error) error {
	copied := append([]chatMessage(nil), messages...)
	s.mu.Lock()
	s.requests = append(s.requests, copied)
	s.mu.Unlock()
	for _, chunk := range s.chunks {
		if err := onChunk(chunk); err != nil {
			return err
		}
	}
	s.startOnce.Do(func() { close(s.started) })
	<-ctx.Done()
	s.mu.Lock()
	s.canceled = true
	s.mu.Unlock()
	return ctx.Err()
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
