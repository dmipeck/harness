package main

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestShellRequestAppearsBeforeCommandRuns(t *testing.T) {
	marker := filepath.Join(t.TempDir(), "ran")
	command := "touch " + marker
	stream := &fakeToolStream{steps: []fakeToolStep{
		{command: command},
		{chunks: []string{"done"}},
	}}
	pending := make(chan string, 1)
	handler := newChatService(stream, func(name string, data any) {
		if name != eventShellRequest {
			return
		}
		req, ok := data.(shellRequestEvent)
		if !ok {
			t.Errorf("shell request data type %T, want shellRequestEvent", data)
			return
		}
		pending <- req.Command
	})

	done := startAsk(handler, "Please make a marker")
	var seen string
	select {
	case seen = <-pending:
	case <-time.After(2 * time.Second):
		t.Fatal("pending shell request did not appear")
	}
	if seen != command {
		t.Fatalf("pending command = %q, want %q", seen, command)
	}
	if _, err := os.Stat(marker); err == nil {
		t.Fatal("command ran before it was approved")
	}
	handler.Approve()
	waitForAsk(t, done)
}

func TestApproveRunsCommandAndReturnsOutputToModel(t *testing.T) {
	stream := &fakeToolStream{steps: []fakeToolStep{
		{command: `printf %s approved-output`},
		{chunks: []string{"done"}},
	}}
	pending := make(chan struct{}, 1)
	handler := newChatService(stream, func(name string, data any) {
		if name == eventShellRequest {
			pending <- struct{}{}
		}
	})

	done := startAsk(handler, "Print the approval marker")
	waitForShellRequest(t, pending)
	handler.Approve()
	waitForAsk(t, done)

	if len(stream.requests) != 2 {
		t.Fatalf("provider requests = %d, want 2", len(stream.requests))
	}
	got := toolResultContent(t, stream.requests[1])
	if got != "approved-output" {
		t.Fatalf("tool result = %q, want approved-output", got)
	}
}

func TestCompoundAndUnparseableCommandsStillAsk(t *testing.T) {
	for _, command := range []string{
		`printf one && printf two`,
		`this is not valid $((`,
	} {
		stream := approveAndFinish(command)
		var seen string
		pending := make(chan string, 1)
		handler := newChatService(stream, func(name string, data any) {
			if name != eventShellRequest {
				return
			}
			req := data.(shellRequestEvent)
			pending <- req.Command
		})

		done := startAsk(handler, "Run this")
		select {
		case seen = <-pending:
		case <-time.After(2 * time.Second):
			t.Fatalf("command %q did not ask", command)
		}
		if seen != command {
			t.Fatalf("pending command = %q, want %q", seen, command)
		}
		handler.Reject()
		waitForAsk(t, done)
	}
}

func TestSeveralApprovedCommandsRunUntilFinalAnswer(t *testing.T) {
	stream := &fakeToolStream{steps: []fakeToolStep{
		{command: `printf %s one`},
		{command: `printf %s two`},
		{chunks: []string{"both ran"}},
	}}
	pending := make(chan struct{}, 2)
	var chunks []string
	handler := newChatService(stream, func(name string, data any) {
		if name == eventShellRequest {
			pending <- struct{}{}
		}
		if name == eventAnswerChunk {
			if c, ok := answerChunkText(data); ok {
				chunks = append(chunks, c)
			}
		}
	})

	done := startAsk(handler, "Run two commands")
	waitForShellRequest(t, pending)
	handler.Approve()
	waitForShellRequest(t, pending)
	handler.Approve()
	waitForAsk(t, done)

	if len(stream.requests) != 3 {
		t.Fatalf("provider requests = %d, want 3", len(stream.requests))
	}
	if got := toolResultContent(t, stream.requests[1]); got != "one" {
		t.Fatalf("first tool result = %q, want one", got)
	}
	if got := toolResultContent(t, stream.requests[2]); got != "two" {
		t.Fatalf("second tool result = %q, want two", got)
	}
	if got := strings.Join(chunks, ""); got != "both ran" {
		t.Fatalf("final answer = %q, want both ran", got)
	}
}

func TestShellOutputIsCappedAt32KiB(t *testing.T) {
	stream := approveAndFinish(`dd if=/dev/zero bs=1024 count=40 status=none | tr '\0' 'a'`)
	var result shellResultEvent
	pending := make(chan struct{}, 1)
	handler := newChatService(stream, func(name string, data any) {
		if name == eventShellRequest {
			pending <- struct{}{}
		}
		if name == eventShellResult {
			result = data.(shellResultEvent)
		}
	})

	done := startAsk(handler, "Print a lot")
	waitForShellRequest(t, pending)
	handler.Approve()
	waitForAsk(t, done)

	if len(result.Output) != shellOutputCap {
		t.Fatalf("window output length = %d, want %d", len(result.Output), shellOutputCap)
	}
	got := toolResultContent(t, stream.requests[1])
	if len(got) != shellOutputCap {
		t.Fatalf("model tool result length = %d, want %d", len(got), shellOutputCap)
	}
}

func TestApprovedCommandStreamsOutputChunksBeforeResult(t *testing.T) {
	stream := approveAndFinish(`printf 'one\n'; sleep 0.15; printf 'two\n'`)
	var chunks []string
	resultSeen := false
	chunkBeforeResult := false
	pending := make(chan struct{}, 1)
	handler := newChatService(stream, func(name string, data any) {
		if name == eventShellRequest {
			pending <- struct{}{}
		}
		if name == eventShellChunk {
			if !resultSeen {
				chunkBeforeResult = true
			}
			ev := data.(shellChunkEvent)
			chunks = append(chunks, ev.Chunk)
		}
		if name == eventShellResult {
			resultSeen = true
		}
	})

	done := startAsk(handler, "Print slowly")
	waitForShellRequest(t, pending)
	handler.Approve()
	waitForAsk(t, done)

	if !chunkBeforeResult {
		t.Fatal("expected shell-chunk events before shell-result")
	}
	if got := strings.Join(chunks, ""); !strings.Contains(got, "one") || !strings.Contains(got, "two") {
		t.Fatalf("streamed chunks = %q, want one and two", got)
	}
	if got := toolResultContent(t, stream.requests[1]); got != "one\ntwo\n" {
		t.Fatalf("model tool result = %q, want one\\ntwo\\n", got)
	}
}

func TestFailedCommandKeepsErrorResponseAndContinuesTurn(t *testing.T) {
	command := `printf 'failed-output\n' >&2; exit 2`
	stream := &fakeToolStream{steps: []fakeToolStep{
		{command: command},
		{chunks: []string{"recovered"}},
	}}
	var result shellResultEvent
	pending := make(chan struct{}, 1)
	handler := newChatService(stream, func(name string, data any) {
		if name == eventShellRequest {
			pending <- struct{}{}
		}
		if name == eventShellResult {
			result = data.(shellResultEvent)
		}
	})

	done := startAsk(handler, "Run a failing command")
	waitForShellRequest(t, pending)
	handler.Approve()
	waitForAsk(t, done)

	if result.Output != "failed-output\n" {
		t.Fatalf("shell-result output = %q, want failed-output\\n", result.Output)
	}
	if got := toolResultContent(t, stream.requests[1]); !strings.Contains(got, "failed-output") {
		t.Fatalf("model tool result = %q, want failed-output", got)
	}
	traces := handler.liveTranscript()[0].Traces
	if len(traces) != 1 || traces[0].Command != command || traces[0].Output != "failed-output\n" {
		t.Fatalf("failed command trace = %#v", traces)
	}
	if !strings.Contains(traces[0].Error, "exit status 2") {
		t.Fatalf("failed command Error = %q, want exit status 2", traces[0].Error)
	}
}

func TestRejectDoesNotRunCommandAndContinuesTurn(t *testing.T) {
	marker := filepath.Join(t.TempDir(), "ran")
	stream := &fakeToolStream{steps: []fakeToolStep{
		{command: "touch " + marker},
		{chunks: []string{"I will skip that command."}},
	}}
	pending := make(chan struct{}, 1)
	var chunks []string
	handler := newChatService(stream, func(name string, data any) {
		if name == eventShellRequest {
			pending <- struct{}{}
		}
		if name == eventAnswerChunk {
			if c, ok := answerChunkText(data); ok {
				chunks = append(chunks, c)
			}
		}
	})

	done := startAsk(handler, "Please make a marker")
	waitForShellRequest(t, pending)
	handler.Reject()
	waitForAsk(t, done)

	if _, err := os.Stat(marker); err == nil {
		t.Fatal("rejected command ran")
	}
	if len(stream.requests) != 2 {
		t.Fatalf("provider requests = %d, want 2", len(stream.requests))
	}
	if got := toolResultContent(t, stream.requests[1]); got != shellRejected {
		t.Fatalf("tool result = %q, want %q", got, shellRejected)
	}
	if got := strings.Join(chunks, ""); got != "I will skip that command." {
		t.Fatalf("continued answer = %q, want I will skip that command.", got)
	}
}

func TestApprovedCommandUsesWorkspaceAsWorkingDirectory(t *testing.T) {
	workspace := t.TempDir()
	t.Chdir(workspace)
	stream := approveAndFinish(`pwd`)
	handler, pending := chatWaitingForShell(stream)

	done := startAsk(handler, "Where are we?")
	waitForShellRequest(t, pending)
	handler.Approve()
	waitForAsk(t, done)

	got := strings.TrimSpace(toolResultContent(t, stream.requests[1]))
	want, err := filepath.EvalSymlinks(workspace)
	if err != nil {
		t.Fatal(err)
	}
	gotResolved, err := filepath.EvalSymlinks(got)
	if err != nil {
		t.Fatal(err)
	}
	if gotResolved != want {
		t.Fatalf("command cwd = %q, want Workspace %q", gotResolved, want)
	}
}

func TestMissingWorkspaceFailsToolAndDoesNotRunCommand(t *testing.T) {
	marker := filepath.Join(t.TempDir(), "ran")
	missing := filepath.Join(t.TempDir(), "missing-workspace")
	stream := approveAndFinish("touch " + marker)
	pending := make(chan struct{}, 1)
	handler := newChatService(stream, func(name string, _ any) {
		if name == eventShellRequest {
			pending <- struct{}{}
		}
	})
	handler.workspace = missing

	done := startAsk(handler, "Please make a marker")
	waitForShellRequest(t, pending)
	handler.Approve()
	waitForAskError(t, done)

	if _, err := os.Stat(marker); err == nil {
		t.Fatal("command ran with a missing Workspace")
	}
}

func TestMissingWorkspaceShowsToolFailureInChat(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "missing-workspace")
	stream := approveAndFinish(`printf %s should-not-run`)
	pending := make(chan struct{}, 1)
	var providerError string
	handler := newChatService(stream, func(name string, data any) {
		if name == eventShellRequest {
			pending <- struct{}{}
		}
		if name == eventProviderError {
			text, ok := providerErrorText(data)
			if !ok {
				t.Fatalf("provider error data type %T, want providerErrorEvent", data)
			}
			providerError = text
		}
	})
	handler.workspace = missing

	done := startAsk(handler, "Run a command")
	waitForShellRequest(t, pending)
	handler.Approve()
	err := waitForAskError(t, done)
	if err == nil {
		t.Fatal("expected missing Workspace to fail the Tool")
	}
	if providerError == "" {
		t.Fatal("expected Tool failure to show an error in the chat")
	}
	if providerError != err.Error() {
		t.Fatalf("chat error = %q, want %q", providerError, err.Error())
	}
}

func TestToolFailureKeepsEarlierTurns(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "missing-workspace")
	stream := &fakeToolStream{steps: []fakeToolStep{
		{chunks: []string{"Four"}},
		{command: `printf %s should-not-run`},
	}}
	pending := make(chan struct{}, 1)
	handler := newChatService(stream, func(name string, _ any) {
		if name == eventShellRequest {
			pending <- struct{}{}
		}
	})
	handler.workspace = missing

	if err := handler.Ask("What is two plus two?"); err != nil {
		t.Fatal(err)
	}
	done := startAsk(handler, "Run a command")
	waitForShellRequest(t, pending)
	handler.Approve()
	waitForAskError(t, done)

	if len(handler.liveTranscript()) == 0 {
		t.Fatal("expected earlier turns to stay in the transcript")
	}
	if handler.liveTranscript()[0].Question != "What is two plus two?" || handler.liveTranscript()[0].Answer != "Four" {
		t.Fatalf("earlier turn = %#v, want question and answer preserved", handler.liveTranscript()[0])
	}
}

func TestAskSucceedsAfterToolFailure(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "missing-workspace")
	stream := &fakeToolStream{steps: []fakeToolStep{
		{chunks: []string{"Four"}},
		{command: `printf %s should-not-run`},
		{chunks: []string{"Six"}},
	}}
	pending := make(chan struct{}, 1)
	var chunks []string
	handler := newChatService(stream, func(name string, data any) {
		if name == eventShellRequest {
			pending <- struct{}{}
		}
		if name == eventAnswerChunk {
			if c, ok := answerChunkText(data); ok {
				chunks = append(chunks, c)
			}
		}
	})
	handler.workspace = missing

	if err := handler.Ask("What is two plus two?"); err != nil {
		t.Fatal(err)
	}
	done := startAsk(handler, "Run a command")
	waitForShellRequest(t, pending)
	handler.Approve()
	waitForAskError(t, done)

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
		chatMessage{Role: "user", Content: "Run a command"},
		chatMessage{Role: "assistant", Content: ""},
		chatMessage{Role: "tool", Content: errMissingWorkspace.Error()},
		chatMessage{Role: "user", Content: "What is two plus four?"},
	)
	if handler.liveTranscript()[0].Question != "What is two plus two?" || handler.liveTranscript()[0].Answer != "Four" {
		t.Fatalf("earlier turn lost after retry: %#v", handler.liveTranscript())
	}
	last := handler.liveTranscript()[len(handler.liveTranscript())-1]
	if last.Question != "What is two plus four?" || last.Answer != "Six" {
		t.Fatalf("retry turn = %#v, want question and answer Six", last)
	}
}

func unusableWorkspace(t *testing.T) string {
	t.Helper()
	workspace := t.TempDir()
	if err := os.Chmod(workspace, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = os.Chmod(workspace, 0o755)
	})
	return workspace
}

func TestCommandStartFailureFailsToolAndShowsError(t *testing.T) {
	workspace := unusableWorkspace(t)
	stream := approveAndFinish(`printf %s should-not-run`)
	pending := make(chan struct{}, 1)
	var providerError string
	handler := newChatService(stream, func(name string, data any) {
		if name == eventShellRequest {
			pending <- struct{}{}
		}
		if name == eventProviderError {
			text, ok := providerErrorText(data)
			if !ok {
				t.Fatalf("provider error data type %T, want providerErrorEvent", data)
			}
			providerError = text
		}
	})
	handler.workspace = workspace

	done := startAsk(handler, "Run a command")
	waitForShellRequest(t, pending)
	handler.Approve()
	err := waitForAskError(t, done)
	if err == nil {
		t.Fatal("expected command start failure to fail the Tool")
	}
	if providerError == "" {
		t.Fatal("expected Tool failure to show an error in the chat")
	}
	if providerError != err.Error() {
		t.Fatalf("chat error = %q, want %q", providerError, err.Error())
	}
	if len(stream.requests) != 1 {
		t.Fatalf("provider requests = %d, want 1 so the model is not called again with an empty Tool result", len(stream.requests))
	}
}

func TestCommandStartFailureKeepsEarlierTurns(t *testing.T) {
	workspace := unusableWorkspace(t)
	stream := &fakeToolStream{steps: []fakeToolStep{
		{chunks: []string{"Four"}},
		{command: `printf %s should-not-run`},
		{chunks: []string{"continued without output"}},
	}}
	pending := make(chan struct{}, 1)
	handler := newChatService(stream, func(name string, _ any) {
		if name == eventShellRequest {
			pending <- struct{}{}
		}
	})
	handler.workspace = workspace

	if err := handler.Ask("What is two plus two?"); err != nil {
		t.Fatal(err)
	}
	done := startAsk(handler, "Run a command")
	waitForShellRequest(t, pending)
	handler.Approve()
	waitForAskError(t, done)

	if len(handler.liveTranscript()) == 0 {
		t.Fatal("expected earlier turns to stay in the transcript")
	}
	if handler.liveTranscript()[0].Question != "What is two plus two?" || handler.liveTranscript()[0].Answer != "Four" {
		t.Fatalf("earlier turn = %#v, want question and answer preserved", handler.liveTranscript()[0])
	}
}

func TestAskSucceedsAfterCommandStartFailure(t *testing.T) {
	workspace := unusableWorkspace(t)
	stream := &fakeToolStream{steps: []fakeToolStep{
		{chunks: []string{"Four"}},
		{command: `printf %s should-not-run`},
		{chunks: []string{"Six"}},
	}}
	pending := make(chan struct{}, 1)
	var chunks []string
	handler := newChatService(stream, func(name string, data any) {
		if name == eventShellRequest {
			pending <- struct{}{}
		}
		if name == eventAnswerChunk {
			if c, ok := answerChunkText(data); ok {
				chunks = append(chunks, c)
			}
		}
	})
	handler.workspace = workspace

	if err := handler.Ask("What is two plus two?"); err != nil {
		t.Fatal(err)
	}
	done := startAsk(handler, "Run a command")
	waitForShellRequest(t, pending)
	handler.Approve()
	waitForAskError(t, done)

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
		chatMessage{Role: "user", Content: "Run a command"},
		chatMessage{Role: "assistant", Content: ""},
		chatMessage{Role: "tool", Content: "fork/exec /bin/sh: permission denied"},
		chatMessage{Role: "user", Content: "What is two plus four?"},
	)
	if handler.liveTranscript()[0].Question != "What is two plus two?" || handler.liveTranscript()[0].Answer != "Four" {
		t.Fatalf("earlier turn lost after retry: %#v", handler.liveTranscript())
	}
	last := handler.liveTranscript()[len(handler.liveTranscript())-1]
	if last.Question != "What is two plus four?" || last.Answer != "Six" {
		t.Fatalf("retry turn = %#v, want question and answer Six", last)
	}
}

func TestConfiguredWorkspaceIsCommandWorkingDirectory(t *testing.T) {
	workspace := t.TempDir()
	t.Chdir(t.TempDir())
	stream := approveAndFinish(`pwd`)
	handler, pending := chatWaitingForShell(stream)
	handler.workspace = workspace

	done := startAsk(handler, "Where are we?")
	waitForShellRequest(t, pending)
	handler.Approve()
	waitForAsk(t, done)

	got := strings.TrimSpace(toolResultContent(t, stream.requests[1]))
	want, err := filepath.EvalSymlinks(workspace)
	if err != nil {
		t.Fatal(err)
	}
	gotResolved, err := filepath.EvalSymlinks(got)
	if err != nil {
		t.Fatal(err)
	}
	if gotResolved != want {
		t.Fatalf("command cwd = %q, want configured Workspace %q", gotResolved, want)
	}
}

func TestApprovedCommandSeesStdinEOF(t *testing.T) {
	stream := approveAndFinish(`cat`)
	handler, pending := chatWaitingForShell(stream)

	done := startAsk(handler, "Read stdin")
	waitForShellRequest(t, pending)
	handler.Approve()
	waitForAsk(t, done)

	if got := toolResultContent(t, stream.requests[1]); got != "" {
		t.Fatalf("stdin-reading command output = %q, want empty EOF", got)
	}
}

func TestApprovedCommandInheritsHostEnvironment(t *testing.T) {
	t.Setenv("HARNESS_SHELL_MARKER", "from-host")
	stream := approveAndFinish(`printf %s "$HARNESS_SHELL_MARKER"`)
	handler, pending := chatWaitingForShell(stream)

	done := startAsk(handler, "Print the host marker")
	waitForShellRequest(t, pending)
	handler.Approve()
	waitForAsk(t, done)

	if got := toolResultContent(t, stream.requests[1]); got != "from-host" {
		t.Fatalf("inherited environment = %q, want from-host", got)
	}
}

func TestNoCommandTimeoutAppliesUnlessConfigured(t *testing.T) {
	marker := filepath.Join(t.TempDir(), "finished")
	stream := approveAndFinish("sleep 0.3 && touch " + marker)
	handler, pending := chatWaitingForShell(stream)

	done := startAsk(handler, "Wait a moment then mark")
	waitForShellRequest(t, pending)
	handler.Approve()
	waitForAsk(t, done)

	if _, err := os.Stat(marker); err != nil {
		t.Fatal("command was stopped even though no timeout is configured")
	}
	if got := toolResultContent(t, stream.requests[1]); got == "The command timed out." {
		t.Fatal("tool result reported a timeout with no timeout configured")
	}
}

func TestConfiguredTimeoutStopsLongCommandAndContinuesTurn(t *testing.T) {
	marker := filepath.Join(t.TempDir(), "finished")
	stream := &fakeToolStream{steps: []fakeToolStep{
		{command: "sleep 10 && touch " + marker},
		{chunks: []string{"The command ran too long."}},
	}}
	var chunks []string
	pending := make(chan struct{}, 1)
	handler := newChatService(stream, func(name string, data any) {
		if name == eventShellRequest {
			pending <- struct{}{}
		}
		if name == eventAnswerChunk {
			if c, ok := answerChunkText(data); ok {
				chunks = append(chunks, c)
			}
		}
	})
	handler.commandTimeout = 200 * time.Millisecond

	done := startAsk(handler, "Run a long command")
	waitForShellRequest(t, pending)
	started := time.Now()
	handler.Approve()
	waitForAsk(t, done)
	if elapsed := time.Since(started); elapsed > 2*time.Second {
		t.Fatalf("timed-out command took %s, want it stopped promptly", elapsed)
	}

	if _, err := os.Stat(marker); err == nil {
		t.Fatal("timed-out command kept running after the timeout")
	}
	if len(stream.requests) != 2 {
		t.Fatalf("provider requests = %d, want 2", len(stream.requests))
	}
	if got := toolResultContent(t, stream.requests[1]); got != "The command timed out." {
		t.Fatalf("tool result = %q, want The command timed out.", got)
	}
	if got := strings.Join(chunks, ""); got != "The command ran too long." {
		t.Fatalf("continued answer = %q, want The command ran too long.", got)
	}
}

func approveAndFinish(command string) *fakeToolStream {
	return &fakeToolStream{steps: []fakeToolStep{
		{command: command},
		{chunks: []string{"done"}},
	}}
}

func chatWaitingForShell(stream modelStream) (*ChatService, <-chan struct{}) {
	pending := make(chan struct{}, 1)
	handler := newChatService(stream, func(name string, _ any) {
		if name == eventShellRequest {
			pending <- struct{}{}
		}
	})
	return handler, pending
}

func waitForShellRequest(t *testing.T, pending <-chan struct{}) {
	t.Helper()
	select {
	case <-pending:
	case <-time.After(2 * time.Second):
		t.Fatal("pending shell request did not appear")
	}
}

func toolResultContent(t *testing.T, messages []chatMessage) string {
	t.Helper()
	for i := len(messages) - 1; i >= 0; i-- {
		if messages[i].Role == "tool" {
			return messages[i].Content
		}
	}
	t.Fatalf("follow-up request missing tool result: %#v", messages)
	return ""
}

func TestCancelAbortsInFlightProviderRequest(t *testing.T) {
	stream := newFakeCancelStream(fakeStreamCall{waitForCancel: true})
	handler := newChatService(stream, func(string, any) {})

	cancelAskInFlight(t, handler, stream.started, "What is two plus two?")

	if !stream.aborted() {
		t.Fatal("expected cancel to abort the in-flight provider request")
	}
}

func TestCancelKeepsPromptOnNextRequest(t *testing.T) {
	stream := newFakeCancelStream(
		fakeStreamCall{waitForCancel: true},
		fakeStreamCall{chunks: []string{"Six"}},
	)
	handler := newChatService(stream, func(string, any) {})

	cancelAskInFlight(t, handler, stream.started, "What is two plus two?")

	if err := handler.Ask("What is three plus three?"); err != nil {
		t.Fatal(err)
	}
	if len(stream.requests) != 2 {
		t.Fatalf("provider requests = %d, want 2", len(stream.requests))
	}
	assertTurnMessages(t, stream.requests[1],
		chatMessage{Role: "user", Content: "What is two plus two?"},
		chatMessage{Role: "user", Content: "What is three plus three?"},
	)
}

func TestCancelAfterPartialTextKeepsPromptButOmitsPartialAnswer(t *testing.T) {
	stream := newFakeCancelStream(
		fakeStreamCall{chunks: []string{"Fo", "ur"}, waitForCancel: true},
		fakeStreamCall{chunks: []string{"Six"}},
	)
	var chunks []string
	handler := newChatService(stream, func(name string, data any) {
		if name != eventAnswerChunk {
			return
		}
		if c, ok := answerChunkText(data); ok {
			chunks = append(chunks, c)
		}
	})

	done := startAsk(handler, "What is two plus two?")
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
		chatMessage{Role: "user", Content: "What is two plus two?"},
		chatMessage{Role: "user", Content: "What is three plus three?"},
	)
}

func TestCancelKeepsEarlierFinishedTurnOnNextRequest(t *testing.T) {
	stream := newFakeCancelStream(
		fakeStreamCall{chunks: []string{"Four"}},
		fakeStreamCall{chunks: []string{"Si"}, waitForCancel: true},
		fakeStreamCall{chunks: []string{"Eight"}},
	)
	handler := newChatService(stream, func(string, any) {})

	if err := handler.Ask("What is two plus two?"); err != nil {
		t.Fatal(err)
	}

	cancelAskInFlight(t, handler, stream.started, "What is three plus three?")

	if err := handler.Ask("What is four plus four?"); err != nil {
		t.Fatal(err)
	}
	if len(stream.requests) != 3 {
		t.Fatalf("provider requests = %d, want 3", len(stream.requests))
	}
	assertTurnMessages(t, stream.requests[2],
		chatMessage{Role: "user", Content: "What is two plus two?"},
		chatMessage{Role: "assistant", Content: "Four"},
		chatMessage{Role: "user", Content: "What is three plus three?"},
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
	stream := newFakeCancelStream(fakeStreamCall{chunks: []string{"Four"}, waitForCancel: true})
	var providerError string
	handler := newChatService(stream, func(name string, data any) {
		if name != eventProviderError {
			return
		}
		providerError, _ = providerErrorText(data)
	})

	cancelAskInFlight(t, handler, stream.started, "What is two plus two?")
	if providerError != "" {
		t.Fatalf("provider error after cancel = %q, want none", providerError)
	}
}

func TestCancelBeforeAskStartsAbortsTurn(t *testing.T) {
	stream := newFakeCancelStream(
		fakeStreamCall{waitForCancel: true},
		fakeStreamCall{chunks: []string{"Six"}},
	)
	handler := newChatService(stream, func(string, any) {})

	if !handler.CancelTurn(1) {
		t.Fatal("expected cancel before Ask to record the turn")
	}
	if err := handler.AskTurn("What is two plus two?", 1); err != nil {
		t.Fatal(err)
	}
	if !stream.aborted() {
		t.Fatal("expected cancel before Ask to abort the provider request")
	}
	if err := handler.AskTurn("What is three plus three?", 2); err != nil {
		t.Fatal(err)
	}
	if len(stream.requests) != 2 {
		t.Fatalf("provider requests = %d, want 2", len(stream.requests))
	}
	assertTurnMessages(t, stream.requests[1],
		chatMessage{Role: "user", Content: "What is two plus two?"},
		chatMessage{Role: "user", Content: "What is three plus three?"},
	)
}

func TestCancelKeepsPromptWhenStreamReturnsNilAfterCancel(t *testing.T) {
	stream := newFakeCancelStream(
		fakeStreamCall{chunks: []string{"Four"}, waitForCancel: true, returnNilOnCancel: true},
		fakeStreamCall{chunks: []string{"Six"}},
	)
	handler := newChatService(stream, func(string, any) {})

	cancelAskInFlight(t, handler, stream.started, "What is two plus two?")

	if err := handler.Ask("What is three plus three?"); err != nil {
		t.Fatal(err)
	}
	if len(stream.requests) != 2 {
		t.Fatalf("provider requests = %d, want 2", len(stream.requests))
	}
	assertTurnMessages(t, stream.requests[1],
		chatMessage{Role: "user", Content: "What is two plus two?"},
		chatMessage{Role: "user", Content: "What is three plus three?"},
	)
}

func TestCancelAfterStreamReturnedKeepsFinishedAnswer(t *testing.T) {
	stream := newFakeCancelStream(
		fakeStreamCall{chunks: []string{"Four"}},
		fakeStreamCall{chunks: []string{"Six"}},
	)
	var handler *ChatService
	var canceledAfterFinish bool
	handler = newChatService(stream, func(name string, data any) {
		if name != eventAnswerDone {
			return
		}
		canceledAfterFinish = handler.CancelTurn(1)
	})

	if err := handler.AskTurn("What is two plus two?", 1); err != nil {
		t.Fatal(err)
	}
	if canceledAfterFinish {
		t.Fatal("expected cancel after the stream returned to do nothing")
	}
	if err := handler.AskTurn("What is three plus three?", 2); err != nil {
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

func TestCancelAbortsTurnWaitingForApproval(t *testing.T) {
	marker := filepath.Join(t.TempDir(), "ran")
	stream := &fakeToolStream{steps: []fakeToolStep{
		{command: "touch " + marker},
		{chunks: []string{"should not answer"}},
	}}
	handler, pending := chatWaitingForShell(stream)

	done := startAsk(handler, "Please make a marker")
	waitForShellRequest(t, pending)
	handler.Cancel()
	waitForAsk(t, done)

	if _, err := os.Stat(marker); err == nil {
		t.Fatal("canceled command ran")
	}
	if len(stream.requests) != 1 {
		t.Fatalf("provider requests = %d, want 1", len(stream.requests))
	}
}

func TestCancelStopsRunningCommandAndAbortsTurn(t *testing.T) {
	dir := t.TempDir()
	started := filepath.Join(dir, "started")
	finished := filepath.Join(dir, "finished")
	command := "touch " + started + " && sleep 5 && touch " + finished
	stream := &fakeToolStream{steps: []fakeToolStep{
		{command: command},
		{chunks: []string{"should not answer"}},
	}}
	handler, pending := chatWaitingForShell(stream)

	done := startAsk(handler, "Run a long command")
	waitForShellRequest(t, pending)
	handler.Approve()
	waitForFile(t, started)
	handler.Cancel()
	waitForAsk(t, done)

	time.Sleep(200 * time.Millisecond)
	if _, err := os.Stat(finished); err == nil {
		t.Fatal("canceled command kept running")
	}
	if len(stream.requests) != 1 {
		t.Fatalf("provider requests = %d, want 1", len(stream.requests))
	}
}

func TestCancelWhileStreamingEmitsChunksWithoutShellResult(t *testing.T) {
	dir := t.TempDir()
	started := filepath.Join(dir, "started")
	command := "touch " + started + "; printf 'partial\\n'; sleep 5"
	stream := &fakeToolStream{steps: []fakeToolStep{
		{command: command},
		{chunks: []string{"should not answer"}},
	}}
	var chunks []string
	gotResult := false
	pending := make(chan struct{}, 1)
	handler := newChatService(stream, func(name string, data any) {
		if name == eventShellRequest {
			pending <- struct{}{}
		}
		if name == eventShellChunk {
			chunks = append(chunks, data.(shellChunkEvent).Chunk)
		}
		if name == eventShellResult {
			gotResult = true
		}
	})

	done := startAsk(handler, "Stream then cancel")
	waitForShellRequest(t, pending)
	handler.Approve()
	waitForFile(t, started)
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) && len(chunks) == 0 {
		time.Sleep(20 * time.Millisecond)
	}
	handler.Cancel()
	waitForAsk(t, done)

	if len(chunks) == 0 {
		t.Fatal("expected streamed chunks before cancel")
	}
	if gotResult {
		t.Fatal("canceled running command should not emit shell-result")
	}
	if len(stream.requests) != 1 {
		t.Fatalf("provider requests = %d, want 1", len(stream.requests))
	}
}

func TestTimeoutResultIsTimeoutMessageOnlyAfterChunks(t *testing.T) {
	stream := &fakeToolStream{steps: []fakeToolStep{
		{command: `printf 'partial\n'; sleep 5`},
		{chunks: []string{"timed out answer"}},
	}}
	var chunks []string
	var result shellResultEvent
	pending := make(chan struct{}, 1)
	handler := newChatService(stream, func(name string, data any) {
		if name == eventShellRequest {
			pending <- struct{}{}
		}
		if name == eventShellChunk {
			chunks = append(chunks, data.(shellChunkEvent).Chunk)
		}
		if name == eventShellResult {
			result = data.(shellResultEvent)
		}
	})
	handler.commandTimeout = 200 * time.Millisecond

	done := startAsk(handler, "Timeout after partial")
	waitForShellRequest(t, pending)
	handler.Approve()
	waitForAsk(t, done)

	if len(chunks) == 0 {
		t.Fatal("expected streamed chunks before timeout")
	}
	if result.Output != shellTimedOut {
		t.Fatalf("shell-result output = %q, want %q", result.Output, shellTimedOut)
	}
	if got := toolResultContent(t, stream.requests[1]); got != shellTimedOut {
		t.Fatalf("model tool result = %q, want %q", got, shellTimedOut)
	}
}

func TestCancelWaitingForApprovalKeepsPromptOnNextRequest(t *testing.T) {
	stream := &fakeToolStream{steps: []fakeToolStep{
		{command: `printf %s hidden`},
		{chunks: []string{"Six"}},
	}}
	handler, pending := chatWaitingForShell(stream)

	done := startAsk(handler, "What is two plus two?")
	waitForShellRequest(t, pending)
	handler.Cancel()
	waitForAsk(t, done)

	if err := handler.Ask("What is three plus three?"); err != nil {
		t.Fatal(err)
	}
	if len(stream.requests) != 2 {
		t.Fatalf("provider requests = %d, want 2", len(stream.requests))
	}
	assertTurnMessages(t, stream.requests[1],
		chatMessage{Role: "user", Content: "What is two plus two?"},
		chatMessage{Role: "user", Content: "What is three plus three?"},
	)
}

func TestCancelRunningCommandKeepsPromptOnNextRequest(t *testing.T) {
	dir := t.TempDir()
	started := filepath.Join(dir, "started")
	command := "touch " + started + " && sleep 5"
	stream := &fakeToolStream{steps: []fakeToolStep{
		{command: command},
		{chunks: []string{"Six"}},
	}}
	handler, pending := chatWaitingForShell(stream)

	done := startAsk(handler, "What is two plus two?")
	waitForShellRequest(t, pending)
	handler.Approve()
	waitForFile(t, started)
	handler.Cancel()
	waitForAsk(t, done)

	if err := handler.Ask("What is three plus three?"); err != nil {
		t.Fatal(err)
	}
	if len(stream.requests) != 2 {
		t.Fatalf("provider requests = %d, want 2", len(stream.requests))
	}
	assertTurnMessages(t, stream.requests[1],
		chatMessage{Role: "user", Content: "What is two plus two?"},
		chatMessage{Role: "user", Content: "What is three plus three?"},
	)
}

func TestAskStaysInFlightWhileCommandWaitsForApproval(t *testing.T) {
	stream := approveAndFinish(`printf %s later`)
	handler, pending := chatWaitingForShell(stream)

	done := startAsk(handler, "Wait for approval")
	waitForShellRequest(t, pending)
	select {
	case err := <-done:
		t.Fatalf("Ask returned while waiting for approval: %v", err)
	case <-time.After(150 * time.Millisecond):
	}
	handler.Approve()
	waitForAsk(t, done)
}

func TestAskStaysInFlightWhileApprovedCommandRuns(t *testing.T) {
	dir := t.TempDir()
	started := filepath.Join(dir, "started")
	command := "touch " + started + " && sleep 1"
	stream := approveAndFinish(command)
	handler, pending := chatWaitingForShell(stream)

	done := startAsk(handler, "Run while queued")
	waitForShellRequest(t, pending)
	handler.Approve()
	waitForFile(t, started)
	select {
	case err := <-done:
		t.Fatalf("Ask returned while the command was running: %v", err)
	case <-time.After(150 * time.Millisecond):
	}
	waitForAskAfterCommand(t, done)
}

func waitForAskAfterCommand(t *testing.T, done <-chan error) {
	t.Helper()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("Ask = %v, want no error", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("Ask did not return after the command finished")
	}
}

func waitForFile(t *testing.T, path string) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if _, err := os.Stat(path); err == nil {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("file %s did not appear", path)
}

func TestAskQueuedSendsQuestionsAsOneRequestInOrder(t *testing.T) {
	stream := &fakeModelStream{chunks: []string{"Eight"}}
	handler := newChatService(stream, func(string, any) {})

	if err := handler.AskQueued([]string{"What is two plus two?", "And three plus three?"}); err != nil {
		t.Fatal(err)
	}
	if len(stream.requests) != 1 {
		t.Fatalf("provider requests = %d, want 1", len(stream.requests))
	}
	assertTurnMessages(t, stream.requests[0],
		chatMessage{Role: "user", Content: "What is two plus two?\nAnd three plus three?"},
	)
	if len(handler.liveTranscript()) != 1 {
		t.Fatalf("transcript turns = %d, want 1", len(handler.liveTranscript()))
	}
	if handler.liveTranscript()[0].Question != "What is two plus two?\nAnd three plus three?" || handler.liveTranscript()[0].Answer != "Eight" {
		t.Fatalf("queued turn = %#v, want one combined question and one answer", handler.liveTranscript()[0])
	}
}

func TestAskQueuedIncludesEarlierFinishedTurn(t *testing.T) {
	stream := &sequencedModelStream{
		steps: []fakeStreamStep{
			{chunks: []string{"Four"}},
			{chunks: []string{"Ten"}},
		},
	}
	handler := newChatService(stream, func(string, any) {})

	if err := handler.Ask("What is two plus two?"); err != nil {
		t.Fatal(err)
	}
	if err := handler.AskQueued([]string{"And three plus three?", "And four plus four?"}); err != nil {
		t.Fatal(err)
	}
	if len(stream.requests) != 2 {
		t.Fatalf("provider requests = %d, want 2", len(stream.requests))
	}
	assertTurnMessages(t, stream.requests[1],
		chatMessage{Role: "user", Content: "What is two plus two?"},
		chatMessage{Role: "assistant", Content: "Four"},
		chatMessage{Role: "user", Content: "And three plus three?\nAnd four plus four?"},
	)
	if len(handler.liveTranscript()) != 2 {
		t.Fatalf("transcript turns = %d, want 2", len(handler.liveTranscript()))
	}
	if handler.liveTranscript()[1].Answer != "Ten" {
		t.Fatalf("queued answer = %q, want Ten", handler.liveTranscript()[1].Answer)
	}
}

func TestAskQueuedRejectsEmptyQuestions(t *testing.T) {
	stream := &fakeModelStream{chunks: []string{"Hello"}}
	handler := newChatService(stream, func(string, any) {})
	if err := handler.AskQueued([]string{"  ", ""}); err == nil {
		t.Fatal("expected empty queued questions to be rejected")
	}
	if len(stream.requests) != 0 {
		t.Fatalf("provider requests = %d, want 0", len(stream.requests))
	}
}

func TestAskEmptyFinishedAnswerShowsError(t *testing.T) {
	assertEmptyFinishedAnswerFails(t, &fakeModelStream{chunks: nil})
}

func TestAskWhitespaceOnlyFinishedAnswerShowsError(t *testing.T) {
	assertEmptyFinishedAnswerFails(t, &fakeModelStream{chunks: []string{"  ", "\n\t"}})
}

func assertEmptyFinishedAnswerFails(t *testing.T, stream modelStream) {
	t.Helper()
	var providerError string
	handler := newChatService(stream, func(name string, data any) {
		if name != eventProviderError {
			return
		}
		text, ok := providerErrorText(data)
		if !ok {
			t.Fatalf("provider error data type %T, want providerErrorEvent", data)
		}
		providerError = text
	})

	if err := handler.Ask("What is two plus two?"); err == nil {
		t.Fatal("expected empty finished answer to fail")
	} else if !errors.Is(err, errEmptyAnswer) {
		t.Fatalf("Ask error = %v, want %v", err, errEmptyAnswer)
	}
	if providerError != errEmptyAnswer.Error() {
		t.Fatalf("provider error event = %q, want %q", providerError, errEmptyAnswer.Error())
	}
}

func TestAskNextRequestIncludesPromptAfterProviderFailure(t *testing.T) {
	stream := &sequencedModelStream{
		steps: []fakeStreamStep{
			{err: errors.New("provider unavailable")},
			{chunks: []string{"Six"}},
		},
	}
	handler := newChatService(stream, func(string, any) {})

	if err := handler.Ask("What is two plus two?"); err == nil {
		t.Fatal("expected provider failure")
	}
	if err := handler.Ask("And three plus three?"); err != nil {
		t.Fatal(err)
	}
	if len(stream.requests) != 2 {
		t.Fatalf("provider requests = %d, want 2", len(stream.requests))
	}
	assertTurnMessages(t, stream.requests[1],
		chatMessage{Role: "user", Content: "What is two plus two?"},
		chatMessage{Role: "user", Content: "And three plus three?"},
	)
}

func TestAskIncludesFailedPromptOnNextRequest(t *testing.T) {
	stream := &sequencedModelStream{
		steps: []fakeStreamStep{
			{chunks: nil},
			{chunks: []string{"Four"}},
			{chunks: []string{"  ", "\n"}, err: nil},
			{chunks: []string{"Six"}},
		},
	}
	handler := newChatService(stream, func(string, any) {})

	if err := handler.Ask("What is two plus two?"); err == nil {
		t.Fatal("expected empty finished answer to fail")
	}
	if len(handler.liveTranscript()) != 1 || handler.liveTranscript()[0].Question != "What is two plus two?" {
		t.Fatalf("empty turn = %#v, want question kept", handler.liveTranscript())
	}
	if handler.liveTranscript()[0].Answer != "" {
		t.Fatalf("empty turn answer = %q, want empty", handler.liveTranscript()[0].Answer)
	}

	if err := handler.Ask("What is two plus two?"); err != nil {
		t.Fatal(err)
	}
	if len(stream.requests) != 2 {
		t.Fatalf("provider requests = %d, want 2", len(stream.requests))
	}
	assertTurnMessages(t, stream.requests[1],
		chatMessage{Role: "user", Content: "What is two plus two?"},
		chatMessage{Role: "user", Content: "What is two plus two?"},
	)

	if err := handler.Ask("What is three plus three?"); err == nil {
		t.Fatal("expected whitespace-only finished answer to fail")
	}
	if err := handler.Ask("What is three plus three?"); err != nil {
		t.Fatal(err)
	}
	if len(stream.requests) != 4 {
		t.Fatalf("provider requests = %d, want 4", len(stream.requests))
	}
	assertTurnMessages(t, stream.requests[3],
		chatMessage{Role: "user", Content: "What is two plus two?"},
		chatMessage{Role: "user", Content: "What is two plus two?"},
		chatMessage{Role: "assistant", Content: "Four"},
		chatMessage{Role: "user", Content: "What is three plus three?"},
		chatMessage{Role: "user", Content: "What is three plus three?"},
	)
	if len(handler.liveTranscript()) < 2 || handler.liveTranscript()[1].Answer != "Four" {
		t.Fatalf("earlier finished turn lost: %#v", handler.liveTranscript())
	}
	last := handler.liveTranscript()[len(handler.liveTranscript())-1]
	if last.Question != "What is three plus three?" || last.Answer != "Six" {
		t.Fatalf("later turn = %#v, want question and answer Six", last)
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
		text, ok := providerErrorText(data)
		if !ok {
			t.Fatalf("provider error data type %T, want providerErrorEvent", data)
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
	if len(handler.liveTranscript()) == 0 {
		t.Fatal("expected earlier turns to stay in the transcript")
	}
	if handler.liveTranscript()[0].Question != "What is two plus two?" || handler.liveTranscript()[0].Answer != "Four" {
		t.Fatalf("earlier turn = %#v, want question and answer preserved", handler.liveTranscript()[0])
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
		if c, ok := answerChunkText(data); ok {
			chunks = append(chunks, c)
		}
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
		chatMessage{Role: "user", Content: "What is three plus three?"},
		chatMessage{Role: "user", Content: "What is two plus four?"},
	)
	if len(handler.liveTranscript()) < 1 || handler.liveTranscript()[0].Question != "What is two plus two?" || handler.liveTranscript()[0].Answer != "Four" {
		t.Fatalf("earlier turn lost after retry: %#v", handler.liveTranscript())
	}
	last := handler.liveTranscript()[len(handler.liveTranscript())-1]
	if last.Question != "What is two plus four?" || last.Answer != "Six" {
		t.Fatalf("retry turn = %#v, want question and answer Six", last)
	}
}

func TestAskMidStreamFailureKeepsPromptButOmitsUnfinishedAnswer(t *testing.T) {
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
		if c, ok := answerChunkText(data); ok {
			chunks = append(chunks, c)
		}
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
		chatMessage{Role: "user", Content: "What is three plus three?"},
		chatMessage{Role: "user", Content: "What is four plus four?"},
	)
}

func TestAskStreamsFakeAnswer(t *testing.T) {
	var chunks []string
	var chunkSession string
	handler := newChatService(&fakeModelStream{chunks: []string{"Hel", "lo"}}, func(name string, data any) {
		if name != eventAnswerChunk {
			return
		}
		ev, ok := data.(answerChunkEvent)
		if !ok {
			t.Fatalf("chunk data type %T, want answerChunkEvent", data)
		}
		chunkSession = ev.SessionID
		chunks = append(chunks, ev.Chunk)
	})

	if err := handler.Ask("What is two plus two?"); err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(chunks, ""); got != "Hello" {
		t.Fatalf("streamed answer = %q, want Hello", got)
	}
	info, _ := handler.CurrentSession()
	if chunkSession == "" || chunkSession != info.ID {
		t.Fatalf("chunk sessionId = %q, want %q", chunkSession, info.ID)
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

func TestAskIncludesEarlierApprovedToolTraceOnLaterQuestion(t *testing.T) {
	command := `printf %s earlier-output`
	stream := &fakeToolStream{steps: []fakeToolStep{
		{command: command},
		{chunks: []string{"The command printed earlier-output."}},
		{chunks: []string{"It printed earlier-output."}},
	}}
	handler, pending := chatWaitingForShell(stream)

	done := startAsk(handler, "Run a command")
	waitForShellRequest(t, pending)
	handler.Approve()
	waitForAsk(t, done)

	if err := handler.Ask("What did that print?"); err != nil {
		t.Fatal(err)
	}
	if len(stream.requests) != 3 {
		t.Fatalf("provider requests = %d, want 3", len(stream.requests))
	}
	assertToolTraceTurn(t, stream.requests[2],
		"Run a command",
		[]toolTraceWant{{
			callID:  "call_shell",
			command: command,
			result:  "earlier-output",
		}},
		"The command printed earlier-output.",
		"What did that print?",
	)
}

func TestAskIncludesEarlierRejectedToolTraceOnLaterQuestion(t *testing.T) {
	command := `printf %s hidden`
	stream := &fakeToolStream{steps: []fakeToolStep{
		{command: command},
		{chunks: []string{"I skipped that command."}},
		{chunks: []string{"It was rejected."}},
	}}
	handler, pending := chatWaitingForShell(stream)

	done := startAsk(handler, "Do not run that")
	waitForShellRequest(t, pending)
	handler.Reject()
	waitForAsk(t, done)

	if err := handler.Ask("Was that command run?"); err != nil {
		t.Fatal(err)
	}
	if len(stream.requests) != 3 {
		t.Fatalf("provider requests = %d, want 3", len(stream.requests))
	}
	assertToolTraceTurn(t, stream.requests[2],
		"Do not run that",
		[]toolTraceWant{{
			callID:  "call_shell",
			command: command,
			result:  shellRejected,
		}},
		"I skipped that command.",
		"Was that command run?",
	)
}

func TestAskIncludesCappedToolOutputOnLaterQuestion(t *testing.T) {
	command := `dd if=/dev/zero bs=1024 count=40 status=none | tr '\0' 'a'`
	stream := &fakeToolStream{steps: []fakeToolStep{
		{command: command},
		{chunks: []string{"That printed a lot."}},
		{chunks: []string{"The earlier output was capped."}},
	}}
	handler, pending := chatWaitingForShell(stream)

	done := startAsk(handler, "Print a lot")
	waitForShellRequest(t, pending)
	handler.Approve()
	waitForAsk(t, done)

	if err := handler.Ask("How much output was kept?"); err != nil {
		t.Fatal(err)
	}
	if len(stream.requests) != 3 {
		t.Fatalf("provider requests = %d, want 3", len(stream.requests))
	}
	got := toolResultContent(t, stream.requests[2])
	if len(got) != shellOutputCap {
		t.Fatalf("later tool result length = %d, want %d", len(got), shellOutputCap)
	}
}

func TestAskIncludesTimedOutToolTraceOnLaterQuestion(t *testing.T) {
	command := "sleep 10"
	stream := &fakeToolStream{steps: []fakeToolStep{
		{command: command},
		{chunks: []string{"The command ran too long."}},
		{chunks: []string{"It timed out."}},
	}}
	handler, pending := chatWaitingForShell(stream)
	handler.commandTimeout = 200 * time.Millisecond

	done := startAsk(handler, "Run a long command")
	waitForShellRequest(t, pending)
	handler.Approve()
	waitForAsk(t, done)

	if err := handler.Ask("Did that command finish?"); err != nil {
		t.Fatal(err)
	}
	if len(stream.requests) != 3 {
		t.Fatalf("provider requests = %d, want 3", len(stream.requests))
	}
	assertToolTraceTurn(t, stream.requests[2],
		"Run a long command",
		[]toolTraceWant{{
			callID:  "call_shell",
			command: command,
			result:  shellTimedOut,
		}},
		"The command ran too long.",
		"Did that command finish?",
	)
}

func TestAskIncludesSeveralEarlierToolTracesOnLaterQuestion(t *testing.T) {
	stream := &fakeToolStream{steps: []fakeToolStep{
		{command: `printf %s one`},
		{command: `printf %s two`},
		{chunks: []string{"both ran"}},
		{chunks: []string{"one then two"}},
	}}
	pending := make(chan struct{}, 2)
	handler := newChatService(stream, func(name string, _ any) {
		if name == eventShellRequest {
			pending <- struct{}{}
		}
	})

	done := startAsk(handler, "Run two commands")
	waitForShellRequest(t, pending)
	handler.Approve()
	waitForShellRequest(t, pending)
	handler.Approve()
	waitForAsk(t, done)

	if err := handler.Ask("What ran?"); err != nil {
		t.Fatal(err)
	}
	if len(stream.requests) != 4 {
		t.Fatalf("provider requests = %d, want 4", len(stream.requests))
	}
	assertToolTraceTurn(t, stream.requests[3],
		"Run two commands",
		[]toolTraceWant{
			{callID: "call_shell", command: `printf %s one`, result: "one"},
			{callID: "call_shell", command: `printf %s two`, result: "two"},
		},
		"both ran",
		"What ran?",
	)
}

func TestCanceledToolTurnKeepsPromptInLaterQuestion(t *testing.T) {
	stream := &fakeToolStream{steps: []fakeToolStep{
		{command: `printf %s kept`},
		{chunks: []string{"kept that output"}},
		{command: `printf %s hidden`},
		{chunks: []string{"later answer"}},
	}}
	handler, pending := chatWaitingForShell(stream)

	done := startAsk(handler, "Keep this")
	waitForShellRequest(t, pending)
	handler.Approve()
	waitForAsk(t, done)

	done = startAsk(handler, "Cancel this")
	waitForShellRequest(t, pending)
	handler.Cancel()
	waitForAsk(t, done)

	if err := handler.Ask("What stayed?"); err != nil {
		t.Fatal(err)
	}
	if len(stream.requests) != 4 {
		t.Fatalf("provider requests = %d, want 4", len(stream.requests))
	}
	assertTurnMessages(t, stream.requests[3],
		chatMessage{Role: "user", Content: "Keep this"},
		chatMessage{Role: "assistant", Content: ""},
		chatMessage{Role: "tool", Content: "kept"},
		chatMessage{Role: "assistant", Content: "kept that output"},
		chatMessage{Role: "user", Content: "Cancel this"},
		chatMessage{Role: "user", Content: "What stayed?"},
	)
}

func TestFailedToolTurnStaysInLaterQuestion(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "missing-workspace")
	stream := &fakeToolStream{steps: []fakeToolStep{
		{command: `printf %s kept`},
		{chunks: []string{"kept that output"}},
		{command: `printf %s should-not-run`},
		{chunks: []string{"later answer"}},
	}}
	handler, pending := chatWaitingForShell(stream)

	done := startAsk(handler, "Keep this")
	waitForShellRequest(t, pending)
	handler.Approve()
	waitForAsk(t, done)

	handler.workspace = missing
	done = startAsk(handler, "Fail this")
	waitForShellRequest(t, pending)
	handler.Approve()
	waitForAskError(t, done)

	handler.workspace = t.TempDir()
	if err := handler.Ask("What stayed?"); err != nil {
		t.Fatal(err)
	}
	if len(stream.requests) != 4 {
		t.Fatalf("provider requests = %d, want 4", len(stream.requests))
	}
	assertTurnMessages(t, stream.requests[3],
		chatMessage{Role: "user", Content: "Keep this"},
		chatMessage{Role: "assistant", Content: ""},
		chatMessage{Role: "tool", Content: "kept"},
		chatMessage{Role: "assistant", Content: "kept that output"},
		chatMessage{Role: "user", Content: "Fail this"},
		chatMessage{Role: "assistant", Content: ""},
		chatMessage{Role: "tool", Content: errMissingWorkspace.Error()},
		chatMessage{Role: "user", Content: "What stayed?"},
	)
}

func TestFailedCommandStartTurnStaysInLaterQuestion(t *testing.T) {
	stream := &fakeToolStream{steps: []fakeToolStep{
		{command: `printf %s kept`},
		{chunks: []string{"kept that output"}},
		{command: `printf %s should-not-run`},
		{chunks: []string{"later answer"}},
	}}
	handler, pending := chatWaitingForShell(stream)

	done := startAsk(handler, "Keep this")
	waitForShellRequest(t, pending)
	handler.Approve()
	waitForAsk(t, done)

	handler.workspace = unusableWorkspace(t)
	done = startAsk(handler, "Fail this")
	waitForShellRequest(t, pending)
	handler.Approve()
	waitForAskError(t, done)

	handler.workspace = t.TempDir()
	if err := handler.Ask("What stayed?"); err != nil {
		t.Fatal(err)
	}
	if len(stream.requests) != 4 {
		t.Fatalf("provider requests = %d, want 4", len(stream.requests))
	}
	assertTurnMessages(t, stream.requests[3],
		chatMessage{Role: "user", Content: "Keep this"},
		chatMessage{Role: "assistant", Content: ""},
		chatMessage{Role: "tool", Content: "kept"},
		chatMessage{Role: "assistant", Content: "kept that output"},
		chatMessage{Role: "user", Content: "Fail this"},
		chatMessage{Role: "assistant", Content: ""},
		chatMessage{Role: "tool", Content: "fork/exec /bin/sh: permission denied"},
		chatMessage{Role: "user", Content: "What stayed?"},
	)
}

func TestOpenAIRequestAdvertisesShellAndSkillTools(t *testing.T) {
	var gotTools []openAITool
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		req := decodeOpenAIChatRequest(t, r)
		gotTools = req.Tools
		writeOpenAISSE(w, "Hello")
	}))
	t.Cleanup(server.Close)

	handler := newChatService(newOpenAIStream(server.URL+"/v1", "test-model", "test-key"), func(string, any) {})
	if err := handler.Ask("What is two plus two?"); err != nil {
		t.Fatal(err)
	}
	if len(gotTools) != 2 {
		t.Fatalf("tools = %#v, want shell and skill tools", gotTools)
	}
	tools := map[string]openAITool{}
	for _, tool := range gotTools {
		if tool.Type != "function" {
			t.Fatalf("tool = %#v, want function", tool)
		}
		tools[tool.Function.Name] = tool
	}
	shell, ok := tools[shellToolName]
	if !ok {
		t.Fatalf("tools = %#v, want shell tool", gotTools)
	}
	if _, ok := shell.Function.Parameters.Properties["command"]; !ok {
		t.Fatalf("shell parameters = %#v, want command string", shell.Function.Parameters)
	}
	skillTool, ok := tools[skillToolName]
	if !ok {
		t.Fatalf("tools = %#v, want skill tool", gotTools)
	}
	if _, ok := skillTool.Function.Parameters.Properties["name"]; !ok {
		t.Fatalf("skill parameters = %#v, want name string", skillTool.Function.Parameters)
	}
	if len(skillTool.Function.Parameters.Required) != 1 || skillTool.Function.Parameters.Required[0] != "name" {
		t.Fatalf("skill required = %#v, want name", skillTool.Function.Parameters.Required)
	}
}

func TestOpenAIStreamedToolCallAssemblesCommandAndReturnsResult(t *testing.T) {
	var requests []openAIChatRequest
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		req := decodeOpenAIChatRequest(t, r)
		requests = append(requests, req)
		if len(requests) == 1 {
			writeOpenAIToolCallSSE(w, "call_1", `{"comm`, `and":"printf %s assembled"}`)
			return
		}
		writeOpenAISSE(w, "done")
	}))
	t.Cleanup(server.Close)

	pending := make(chan string, 1)
	handler := newChatService(newOpenAIStream(server.URL+"/v1", "test-model", "test-key"), func(name string, data any) {
		if name != eventShellRequest {
			return
		}
		pending <- data.(shellRequestEvent).Command
	})
	done := startAsk(handler, "Print the assembled command")
	var command string
	select {
	case command = <-pending:
	case <-time.After(2 * time.Second):
		t.Fatal("pending shell request did not appear")
	}
	if command != "printf %s assembled" {
		t.Fatalf("assembled command = %q, want printf %%s assembled", command)
	}
	handler.Approve()
	waitForAsk(t, done)

	if len(requests) != 2 {
		t.Fatalf("provider requests = %d, want 2", len(requests))
	}
	got := openAIToolResult(t, requests[1].Messages)
	if got != "assembled" {
		t.Fatalf("follow-up tool result = %q, want assembled", got)
	}
}

func TestOpenAILaterQuestionCarriesEarlierToolTraces(t *testing.T) {
	var requests []openAIChatRequest
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		req := decodeOpenAIChatRequest(t, r)
		requests = append(requests, req)
		switch len(requests) {
		case 1:
			writeOpenAIToolCallSSE(w, "call_1", `{"command":"printf %s traced"}`)
		case 2:
			writeOpenAISSE(w, "first answer")
		default:
			writeOpenAISSE(w, "second answer")
		}
	}))
	t.Cleanup(server.Close)

	pending := make(chan struct{}, 1)
	handler := newChatService(newOpenAIStream(server.URL+"/v1", "test-model", "test-key"), func(name string, _ any) {
		if name == eventShellRequest {
			pending <- struct{}{}
		}
	})
	done := startAsk(handler, "Run a command")
	waitForShellRequest(t, pending)
	handler.Approve()
	waitForAsk(t, done)

	if err := handler.Ask("What did that print?"); err != nil {
		t.Fatal(err)
	}
	if len(requests) != 3 {
		t.Fatalf("provider requests = %d, want 3", len(requests))
	}
	assertOpenAIToolTraceTurn(t, requests[2].Messages,
		"Run a command",
		"call_1",
		"printf %s traced",
		"traced",
		"first answer",
		"What did that print?",
	)
}

func TestOpenAIFollowUpCarriesRejection(t *testing.T) {
	var requests []openAIChatRequest
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		req := decodeOpenAIChatRequest(t, r)
		requests = append(requests, req)
		if len(requests) == 1 {
			writeOpenAIToolCallSSE(w, "call_reject", `{"command":"printf %s nope"}`)
			return
		}
		writeOpenAISSE(w, "skipped")
	}))
	t.Cleanup(server.Close)

	pending := make(chan struct{}, 1)
	handler := newChatService(newOpenAIStream(server.URL+"/v1", "test-model", "test-key"), func(name string, _ any) {
		if name == eventShellRequest {
			pending <- struct{}{}
		}
	})
	done := startAsk(handler, "Do not run that")
	waitForShellRequest(t, pending)
	handler.Reject()
	waitForAsk(t, done)

	if len(requests) != 2 {
		t.Fatalf("provider requests = %d, want 2", len(requests))
	}
	got := openAIToolResult(t, requests[1].Messages)
	if got != shellRejected {
		t.Fatalf("follow-up tool result = %q, want %q", got, shellRejected)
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
		if c, ok := answerChunkText(data); ok {
			chunks = append(chunks, c)
		}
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
	Role             string              `json:"role"`
	Content          string              `json:"content"`
	ReasoningContent string              `json:"reasoning_content"`
	ToolCallID       string              `json:"tool_call_id"`
	ToolCalls        []openAIToolCallMsg `json:"tool_calls"`
}

type openAIToolCallMsg struct {
	ID       string `json:"id"`
	Type     string `json:"type"`
	Function struct {
		Name      string `json:"name"`
		Arguments string `json:"arguments"`
	} `json:"function"`
}

type openAITool struct {
	Type     string `json:"type"`
	Function struct {
		Name       string `json:"name"`
		Parameters struct {
			Type       string                    `json:"type"`
			Properties map[string]map[string]any `json:"properties"`
			Required   []string                  `json:"required"`
		} `json:"parameters"`
	} `json:"function"`
}

type openAIChatRequest struct {
	Model    string              `json:"model"`
	Stream   bool                `json:"stream"`
	Messages []openAIChatMessage `json:"messages"`
	Tools    []openAITool        `json:"tools"`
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

func writeOpenAIToolCallSSE(w http.ResponseWriter, id string, argumentChunks ...string) {
	writeOpenAIToolCallNameSSE(w, id, shellToolName, argumentChunks...)
}

func writeOpenAIToolCallNameSSE(w http.ResponseWriter, id, name string, argumentChunks ...string) {
	w.Header().Set("Content-Type", "text/event-stream")
	writeOpenAIToolDelta(w, id, name, "")
	for _, chunk := range argumentChunks {
		writeOpenAIToolDelta(w, "", "", chunk)
	}
	_, _ = io.WriteString(w, "data: [DONE]\n\n")
}

func writeOpenAIToolDelta(w http.ResponseWriter, id, name, arguments string) {
	payload, _ := json.Marshal(map[string]any{
		"choices": []map[string]any{{
			"delta": map[string]any{
				"tool_calls": []map[string]any{{
					"index": 0,
					"id":    id,
					"type":  "function",
					"function": map[string]any{
						"name":      name,
						"arguments": arguments,
					},
				}},
			},
		}},
	})
	_, _ = io.WriteString(w, "data: "+string(payload)+"\n\n")
}

func openAIToolResult(t *testing.T, messages []openAIChatMessage) string {
	t.Helper()
	for i := len(messages) - 1; i >= 0; i-- {
		if messages[i].Role == "tool" {
			return messages[i].Content
		}
	}
	t.Fatalf("follow-up request missing tool result: %#v", messages)
	return ""
}

func assertOpenAIToolTraceTurn(t *testing.T, got []openAIChatMessage, question, callID, command, result, answer, laterQuestion string) {
	t.Helper()
	if len(got) != 5 {
		t.Fatalf("later OpenAI messages = %d, want 5: %#v", len(got), got)
	}
	if got[0].Role != "user" || got[0].Content != question {
		t.Errorf("earlier question = %#v, want user %q", got[0], question)
	}
	if got[1].Role != "assistant" || len(got[1].ToolCalls) != 1 {
		t.Fatalf("tool call message = %#v, want assistant tool_calls", got[1])
	}
	call := got[1].ToolCalls[0]
	if call.ID != callID || call.Function.Name != shellToolName {
		t.Errorf("tool call = %#v, want id %q name %q", call, callID, shellToolName)
	}
	var arguments struct {
		Command string `json:"command"`
	}
	if err := json.Unmarshal([]byte(call.Function.Arguments), &arguments); err != nil {
		t.Fatalf("decode tool arguments: %v", err)
	}
	if arguments.Command != command {
		t.Errorf("tool command = %q, want %q", arguments.Command, command)
	}
	if got[2].Role != "tool" || got[2].ToolCallID != callID || got[2].Content != result {
		t.Errorf("tool result = %#v, want tool %q for %q", got[2], result, callID)
	}
	if got[3].Role != "assistant" || got[3].Content != answer {
		t.Errorf("earlier answer = %#v, want assistant %q", got[3], answer)
	}
	if got[4].Role != "user" || got[4].Content != laterQuestion {
		t.Errorf("later question = %#v, want user %q", got[4], laterQuestion)
	}
}

func chatMessagesFromOpenAI(messages []openAIChatMessage) []chatMessage {
	out := make([]chatMessage, len(messages))
	for i, message := range messages {
		out[i] = chatMessage{Role: message.Role, Content: message.Content}
	}
	return out
}

type toolTraceWant struct {
	callID  string
	command string
	result  string
}

func assertToolTraceTurn(t *testing.T, got []chatMessage, question string, traces []toolTraceWant, answer, laterQuestion string) {
	t.Helper()
	want := []chatMessage{{Role: "user", Content: question}}
	for _, trace := range traces {
		want = append(want,
			chatMessage{Role: "assistant", ToolCalls: []toolCall{{
				ID:      trace.callID,
				Name:    shellToolName,
				Command: trace.command,
			}}},
			chatMessage{Role: "tool", Content: trace.result, ToolCallID: trace.callID},
		)
	}
	want = append(want,
		chatMessage{Role: "assistant", Content: answer},
		chatMessage{Role: "user", Content: laterQuestion},
	)
	if len(got) != len(want) {
		t.Fatalf("provider request messages = %d, want %d: %#v", len(got), len(want), got)
	}
	for i := range want {
		if got[i].Role != want[i].Role || got[i].Content != want[i].Content || got[i].ToolCallID != want[i].ToolCallID {
			t.Errorf("message %d = %#v, want %#v", i, got[i], want[i])
			continue
		}
		if len(got[i].ToolCalls) != len(want[i].ToolCalls) {
			t.Errorf("message %d tool calls = %#v, want %#v", i, got[i].ToolCalls, want[i].ToolCalls)
			continue
		}
		for j := range want[i].ToolCalls {
			if got[i].ToolCalls[j] != want[i].ToolCalls[j] {
				t.Errorf("message %d tool call %d = %#v, want %#v", i, j, got[i].ToolCalls[j], want[i].ToolCalls[j])
			}
		}
	}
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

func (f *fakeModelStream) Stream(_ context.Context, messages []chatMessage, onChunk func(string) error, onReasoning func(string) error) (modelTurn, error) {
	copied := append([]chatMessage(nil), messages...)
	f.requests = append(f.requests, copied)
	for _, chunk := range f.chunks {
		if err := onChunk(chunk); err != nil {
			return modelTurn{}, err
		}
	}
	return modelTurn{}, nil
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

func waitForAskError(t *testing.T, done <-chan error) error {
	t.Helper()
	select {
	case err := <-done:
		if err == nil {
			t.Fatal("expected Ask to fail")
		}
		return err
	case <-time.After(2 * time.Second):
		t.Fatal("Ask did not return after Tool failure")
	}
	return nil
}

func startAsk(handler *ChatService, question string) <-chan error {
	done := make(chan error, 1)
	go func() {
		done <- handler.Ask(question)
	}()
	return done
}

func answerChunkText(data any) (string, bool) {
	switch v := data.(type) {
	case string:
		return v, true
	case answerChunkEvent:
		return v.Chunk, true
	default:
		return "", false
	}
}

func providerErrorText(data any) (string, bool) {
	switch v := data.(type) {
	case string:
		return v, true
	case providerErrorEvent:
		return v.Error, true
	default:
		return "", false
	}
}

func cancelAskInFlight(t *testing.T, handler *ChatService, started <-chan struct{}, question string) {
	t.Helper()
	done := startAsk(handler, question)
	waitForStreamStart(t, started)
	handler.Cancel()
	waitForAsk(t, done)
}

type fakeStreamCall struct {
	chunks            []string
	waitForCancel     bool
	returnNilOnCancel bool
	err               error
}

type fakeCancelStream struct {
	calls     []fakeStreamCall
	next      int
	started   chan struct{}
	startOnce sync.Once
	mu        sync.Mutex
	canceled  bool
	requests  [][]chatMessage
}

func newFakeCancelStream(calls ...fakeStreamCall) *fakeCancelStream {
	return &fakeCancelStream{
		calls:   calls,
		started: make(chan struct{}),
	}
}

func (s *fakeCancelStream) aborted() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.canceled
}

func (s *fakeCancelStream) Stream(ctx context.Context, messages []chatMessage, onChunk func(string) error, onReasoning func(string) error) (modelTurn, error) {
	copied := append([]chatMessage(nil), messages...)
	s.mu.Lock()
	s.requests = append(s.requests, copied)
	next := s.next
	s.next++
	s.mu.Unlock()
	if next >= len(s.calls) {
		return modelTurn{}, errors.New("unexpected extra provider call")
	}
	call := s.calls[next]
	for _, chunk := range call.chunks {
		if err := onChunk(chunk); err != nil {
			return modelTurn{}, err
		}
	}
	if call.waitForCancel {
		s.startOnce.Do(func() { close(s.started) })
		<-ctx.Done()
		s.mu.Lock()
		s.canceled = true
		s.mu.Unlock()
		if call.returnNilOnCancel {
			return modelTurn{}, nil
		}
		return modelTurn{}, ctx.Err()
	}
	return modelTurn{}, call.err
}

func (s *sequencedModelStream) Stream(_ context.Context, messages []chatMessage, onChunk func(string) error, onReasoning func(string) error) (modelTurn, error) {
	copied := append([]chatMessage(nil), messages...)
	s.requests = append(s.requests, copied)
	if s.next >= len(s.steps) {
		return modelTurn{}, errors.New("unexpected extra provider call")
	}
	step := s.steps[s.next]
	s.next++
	for _, chunk := range step.chunks {
		if err := onChunk(chunk); err != nil {
			return modelTurn{}, err
		}
	}
	return modelTurn{}, step.err
}

type fakeToolStep struct {
	chunks  []string
	command string
	skill   string
	before  func()
	err     error
}

type fakeToolStream struct {
	steps    []fakeToolStep
	next     int
	requests [][]chatMessage
}

func (s *fakeToolStream) Stream(_ context.Context, messages []chatMessage, onChunk func(string) error, onReasoning func(string) error) (modelTurn, error) {
	copied := append([]chatMessage(nil), messages...)
	s.requests = append(s.requests, copied)
	if s.next >= len(s.steps) {
		return modelTurn{}, errors.New("unexpected extra provider call")
	}
	step := s.steps[s.next]
	s.next++
	if step.before != nil {
		step.before()
	}
	for _, chunk := range step.chunks {
		if err := onChunk(chunk); err != nil {
			return modelTurn{}, err
		}
	}
	if step.err != nil {
		return modelTurn{}, step.err
	}
	if step.command != "" {
		return modelTurn{Tool: &toolRequest{ID: "call_shell", Name: shellToolName, Command: step.command}}, nil
	}
	if step.skill != "" {
		return modelTurn{Tool: &toolRequest{ID: "call_skill", Name: skillToolName, Skill: step.skill}}, nil
	}
	return modelTurn{}, nil
}
