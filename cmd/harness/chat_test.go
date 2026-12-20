package main

import (
	"context"
	"encoding/json"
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

type fakeModelStream struct {
	chunks []string
}

func (f *fakeModelStream) Stream(_ context.Context, _ string, onChunk func(string) error) error {
	for _, chunk := range f.chunks {
		if err := onChunk(chunk); err != nil {
			return err
		}
	}
	return nil
}
