package main

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
)

// DeepSeek-style thinking-mode providers reject any follow-up request whose
// earlier assistant message omits the reasoning_content the model streamed.
func TestOpenAIThinkingModePassesReasoningContentBackOnFollowUp(t *testing.T) {
	const firstReasoning = "two plus two is four"
	var requests []openAIChatRequest
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		req := decodeOpenAIChatRequest(t, r)
		requests = append(requests, req)
		if len(requests) == 2 && !assistantMessageHasReasoningContent(req.Messages, firstReasoning) {
			writeThinkingMode400(w)
			return
		}
		if len(requests) == 1 {
			writeOpenAIThinkingSSE(w, firstReasoning, "Four")
			return
		}
		writeOpenAIThinkingSSE(w, "three plus three is six", "Six")
	}))
	t.Cleanup(server.Close)

	handler := newChatService(newOpenAIStream(server.URL+"/v1", "test-model", "test-key"), func(string, any) {})
	if err := handler.Ask("What is two plus two?"); err != nil {
		t.Fatal(err)
	}
	if err := handler.Ask("And three plus three?"); err != nil {
		t.Fatalf("follow-up question failed: %v", err)
	}
	if len(requests) != 2 {
		t.Fatalf("provider requests = %d, want 2", len(requests))
	}
}

func assistantMessageHasReasoningContent(messages []openAIChatMessage, want string) bool {
	for _, message := range messages {
		if message.Role == "assistant" && message.ReasoningContent == want {
			return true
		}
	}
	return false
}

func writeOpenAIThinkingSSE(w http.ResponseWriter, reasoning, content string) {
	w.Header().Set("Content-Type", "text/event-stream")
	for _, delta := range []map[string]any{
		{"reasoning_content": reasoning},
		{"content": content},
	} {
		payload, _ := json.Marshal(map[string]any{
			"choices": []map[string]any{{"delta": delta}},
		})
		_, _ = io.WriteString(w, "data: "+string(payload)+"\n\n")
	}
	_, _ = io.WriteString(w, "data: [DONE]\n\n")
}

func TestOpenAIThinkingModePassesReasoningContentBackOnToolCall(t *testing.T) {
	const (
		toolReasoning   = "need to run a command"
		answerReasoning = "seen the tool output"
	)
	var requests []openAIChatRequest
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		req := decodeOpenAIChatRequest(t, r)
		requests = append(requests, req)
		switch len(requests) {
		case 1:
			writeOpenAIThinkingToolCallSSE(w, toolReasoning, "call_1", `{"command":"printf %s hi"}`)
		case 2:
			if !assistantMessageHasReasoningContent(req.Messages, toolReasoning) {
				writeThinkingMode400(w)
				return
			}
			writeOpenAIThinkingSSE(w, answerReasoning, "done")
		default:
			if !assistantMessageHasReasoningContent(req.Messages, toolReasoning) ||
				!assistantMessageHasReasoningContent(req.Messages, answerReasoning) {
				writeThinkingMode400(w)
				return
			}
			writeOpenAIThinkingSSE(w, "second thought", "second answer")
		}
	}))
	t.Cleanup(server.Close)

	pending := make(chan struct{}, 1)
	handler := newChatService(newOpenAIStream(server.URL+"/v1", "test-model", "test-key"), func(name string, _ any) {
		if name == eventShellRequest {
			pending <- struct{}{}
		}
	})
	handler.workspace = t.TempDir()
	done := startAsk(handler, "Run a command")
	waitForShellRequest(t, pending)
	handler.Approve()
	waitForAsk(t, done)

	if err := handler.Ask("What did that print?"); err != nil {
		t.Fatalf("follow-up question failed: %v", err)
	}
	if len(requests) != 3 {
		t.Fatalf("provider requests = %d, want 3", len(requests))
	}
}

func TestOpenAIThinkingModePassesReasoningContentAfterSessionResume(t *testing.T) {
	store := t.TempDir()
	workspace := t.TempDir()

	first := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		decodeOpenAIChatRequest(t, r)
		writeOpenAIThinkingSSE(w, "persisted thought", "First answer")
	}))
	t.Cleanup(first.Close)

	original := newChatService(newOpenAIStream(first.URL+"/v1", "test-model", "test-key"), func(string, any) {})
	original.useSessionStore(store, workspace)
	if err := original.Ask("First question?"); err != nil {
		t.Fatal(err)
	}

	var resumedRequests []openAIChatRequest
	second := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		req := decodeOpenAIChatRequest(t, r)
		resumedRequests = append(resumedRequests, req)
		if !assistantMessageHasReasoningContent(req.Messages, "persisted thought") {
			writeThinkingMode400(w)
			return
		}
		writeOpenAIThinkingSSE(w, "second thought", "Second answer")
	}))
	t.Cleanup(second.Close)

	resumed := newChatService(newOpenAIStream(second.URL+"/v1", "test-model", "test-key"), func(string, any) {})
	resumed.useSessionStore(store, workspace)
	if err := resumed.Ask("Second question?"); err != nil {
		t.Fatalf("follow-up after Session resume failed: %v", err)
	}
	if len(resumedRequests) != 1 {
		t.Fatalf("provider requests after resume = %d, want 1", len(resumedRequests))
	}
}

func writeThinkingMode400(w http.ResponseWriter) {
	w.WriteHeader(http.StatusBadRequest)
	_, _ = io.WriteString(w, `{"error":{"message":"The reasoning_content in the thinking mode must be passed back to the API.","type":"invalid_request_error","param":null,"code":"invalid_request_error"}}`)
}

func writeOpenAIThinkingToolCallSSE(w http.ResponseWriter, reasoning, id, arguments string) {
	w.Header().Set("Content-Type", "text/event-stream")
	payload, _ := json.Marshal(map[string]any{
		"choices": []map[string]any{{
			"delta": map[string]any{
				"reasoning_content": reasoning,
				"tool_calls": []map[string]any{{
					"index": 0,
					"id":    id,
					"type":  "function",
					"function": map[string]any{
						"name":      shellToolName,
						"arguments": arguments,
					},
				}},
			},
		}},
	})
	_, _ = io.WriteString(w, "data: "+string(payload)+"\n\n")
	_, _ = io.WriteString(w, "data: [DONE]\n\n")
}
