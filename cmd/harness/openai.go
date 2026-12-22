package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
)

type openAIStream struct {
	baseURL string
	model   string
	apiKey  string
	client  *http.Client
}

func newOpenAIStream(baseURL, model, apiKey string) *openAIStream {
	return &openAIStream{
		baseURL: strings.TrimRight(baseURL, "/"),
		model:   model,
		apiKey:  apiKey,
		client:  http.DefaultClient,
	}
}

func (s *openAIStream) Stream(ctx context.Context, messages []chatMessage, onChunk func(string) error) (modelTurn, error) {
	payloadMessages := make([]map[string]any, 0, len(messages))
	for _, message := range messages {
		payloadMessages = append(payloadMessages, openAIPayloadMessage(message))
	}
	payload, err := json.Marshal(map[string]any{
		"model":    s.model,
		"stream":   true,
		"messages": payloadMessages,
		"tools": []map[string]any{
			{
				"type": "function",
				"function": map[string]any{
					"name":        shellToolName,
					"description": "Run one shell command on the host after the user approves it.",
					"parameters": map[string]any{
						"type": "object",
						"properties": map[string]any{
							"command": map[string]any{
								"type":        "string",
								"description": "The shell command string to run.",
							},
						},
						"required": []string{"command"},
					},
				},
			},
			{
				"type": "function",
				"function": map[string]any{
					"name":        skillToolName,
					"description": "Load one Skill's instructions by name.",
					"parameters": map[string]any{
						"type": "object",
						"properties": map[string]any{
							"name": map[string]any{
								"type":        "string",
								"description": "The Skill name to load.",
							},
						},
						"required": []string{"name"},
					},
				},
			},
		},
	})
	if err != nil {
		return modelTurn{}, err
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, s.baseURL+"/chat/completions", bytes.NewReader(payload))
	if err != nil {
		return modelTurn{}, err
	}
	req.Header.Set("Content-Type", "application/json")
	if s.apiKey != "" {
		req.Header.Set("Authorization", "Bearer "+s.apiKey)
	}

	resp, err := s.client.Do(req)
	if err != nil {
		return modelTurn{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return modelTurn{}, fmt.Errorf("provider status %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}

	assembled := map[int]*assembledToolCall{}
	scanner := bufio.NewScanner(resp.Body)
	for scanner.Scan() {
		if err := ctx.Err(); err != nil {
			return modelTurn{}, err
		}
		line := strings.TrimSpace(scanner.Text())
		if line == "" || !strings.HasPrefix(line, "data:") {
			continue
		}
		data := strings.TrimSpace(strings.TrimPrefix(line, "data:"))
		if data == "[DONE]" {
			return finishOpenAITurn(assembled)
		}
		var chunk struct {
			Choices []struct {
				Delta struct {
					Content   string `json:"content"`
					ToolCalls []struct {
						Index    int    `json:"index"`
						ID       string `json:"id"`
						Function struct {
							Name      string `json:"name"`
							Arguments string `json:"arguments"`
						} `json:"function"`
					} `json:"tool_calls"`
				} `json:"delta"`
			} `json:"choices"`
		}
		if err := json.Unmarshal([]byte(data), &chunk); err != nil {
			return modelTurn{}, fmt.Errorf("decode stream chunk: %w", err)
		}
		if len(chunk.Choices) == 0 {
			continue
		}
		delta := chunk.Choices[0].Delta
		if delta.Content != "" {
			if err := onChunk(delta.Content); err != nil {
				return modelTurn{}, err
			}
		}
		for _, call := range delta.ToolCalls {
			current := assembled[call.Index]
			if current == nil {
				current = &assembledToolCall{}
				assembled[call.Index] = current
			}
			if call.ID != "" {
				current.id = call.ID
			}
			if call.Function.Name != "" {
				current.name = call.Function.Name
			}
			current.arguments.WriteString(call.Function.Arguments)
		}
	}
	if err := ctx.Err(); err != nil {
		return modelTurn{}, err
	}
	if err := scanner.Err(); err != nil {
		return modelTurn{}, err
	}
	return finishOpenAITurn(assembled)
}

type assembledToolCall struct {
	id        string
	name      string
	arguments strings.Builder
}

func finishOpenAITurn(assembled map[int]*assembledToolCall) (modelTurn, error) {
	call := assembled[0]
	if call == nil {
		return modelTurn{}, nil
	}
	switch call.name {
	case shellToolName:
		command, err := shellCommandFromArguments(call.arguments.String())
		if err != nil {
			return modelTurn{}, err
		}
		return modelTurn{Tool: &toolRequest{ID: call.id, Name: call.name, Command: command}}, nil
	case skillToolName:
		name, err := skillNameFromArguments(call.arguments.String())
		if err != nil {
			return modelTurn{}, err
		}
		return modelTurn{Tool: &toolRequest{ID: call.id, Name: call.name, Skill: name}}, nil
	default:
		return modelTurn{}, nil
	}
}

func shellCommandFromArguments(arguments string) (string, error) {
	var parsed struct {
		Command string `json:"command"`
	}
	if err := json.Unmarshal([]byte(arguments), &parsed); err != nil {
		return "", fmt.Errorf("decode shell arguments: %w", err)
	}
	return parsed.Command, nil
}

func skillNameFromArguments(arguments string) (string, error) {
	var parsed struct {
		Name string `json:"name"`
	}
	if err := json.Unmarshal([]byte(arguments), &parsed); err != nil {
		return "", fmt.Errorf("decode skill arguments: %w", err)
	}
	return parsed.Name, nil
}

func openAIPayloadMessage(message chatMessage) map[string]any {
	payload := map[string]any{
		"role":    message.Role,
		"content": message.Content,
	}
	if message.ToolCallID != "" {
		payload["tool_call_id"] = message.ToolCallID
	}
	if len(message.ToolCalls) == 0 {
		return payload
	}
	calls := make([]map[string]any, 0, len(message.ToolCalls))
	for _, call := range message.ToolCalls {
		args := map[string]string{"command": call.Command}
		if call.Name == skillToolName {
			args = map[string]string{"name": call.Skill}
		}
		arguments, _ := json.Marshal(args)
		calls = append(calls, map[string]any{
			"id":   call.ID,
			"type": "function",
			"function": map[string]any{
				"name":      call.Name,
				"arguments": string(arguments),
			},
		})
	}
	payload["tool_calls"] = calls
	return payload
}
