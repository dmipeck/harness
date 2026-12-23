package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestCreateSessionLeavesNothingToResumeUntilFirstFinishedTurn(t *testing.T) {
	store := t.TempDir()
	workspace := filepath.Join(t.TempDir(), "project")
	stream := &fakeModelStream{chunks: []string{"unused"}}

	svc := newChatService(stream, nil)
	svc.useSessionStore(store, workspace)

	created := svc.CreateSession()
	if created.ID == "" {
		t.Fatal("CreateSession returned empty Session id")
	}
	listed := svc.ListSessions()
	foundCreated := false
	for _, info := range listed {
		if info.ID == created.ID {
			foundCreated = true
		}
	}
	if !foundCreated {
		t.Fatalf("ListSessions = %#v, want the created Session", listed)
	}

	reopened := newChatService(stream, nil)
	reopened.useSessionStore(store, workspace)
	after := reopened.ListSessions()
	if len(after) != 1 {
		t.Fatalf("ListSessions after reopen = %#v, want one fresh empty Session", after)
	}
	if after[0].ID == created.ID {
		t.Fatal("empty Session was resumed before any finished Turn")
	}
	info, turns := reopened.CurrentSession()
	if info.ID != after[0].ID {
		t.Fatalf("CurrentSession id = %q, want %q", info.ID, after[0].ID)
	}
	if len(turns) != 0 {
		t.Fatalf("fresh Session Turns = %#v, want none", turns)
	}
}

func TestFinishedTurnResumesWithTitleAndTurns(t *testing.T) {
	store := t.TempDir()
	workspace := filepath.Join(t.TempDir(), "project")
	stream := &fakeModelStream{chunks: []string{"Go is a language."}}

	svc := newChatService(stream, nil)
	svc.useSessionStore(store, workspace)
	open := svc.CreateSession()

	if err := svc.Ask("What is Go?"); err != nil {
		t.Fatalf("Ask: %v", err)
	}
	info, turns := svc.CurrentSession()
	if info.ID != open.ID {
		t.Fatalf("CurrentSession id = %q, want %q", info.ID, open.ID)
	}
	if info.Title != "What is Go?" {
		t.Fatalf("title = %q, want first question", info.Title)
	}
	if len(turns) != 1 || turns[0].Question != "What is Go?" || turns[0].Answer != "Go is a language." {
		t.Fatalf("Turns = %#v", turns)
	}

	reopened := newChatService(&fakeModelStream{chunks: []string{"unused"}}, nil)
	reopened.useSessionStore(store, workspace)
	resumed, resumedTurns := reopened.CurrentSession()
	if resumed.ID != open.ID {
		t.Fatalf("resumed id = %q, want %q", resumed.ID, open.ID)
	}
	if resumed.Title != "What is Go?" {
		t.Fatalf("resumed title = %q, want What is Go?", resumed.Title)
	}
	if len(resumedTurns) != 1 || resumedTurns[0].Question != "What is Go?" || resumedTurns[0].Answer != "Go is a language." {
		t.Fatalf("resumed Turns = %#v", resumedTurns)
	}
}

func TestResumedSessionIncludesEarlierToolTracesOnLaterAsk(t *testing.T) {
	store := t.TempDir()
	workspace := t.TempDir()
	stream := &fakeToolStream{steps: []fakeToolStep{
		{command: `printf %s trace-one`},
		{chunks: []string{"first answer"}},
	}}
	pending := make(chan struct{}, 1)
	svc := newChatService(stream, func(name string, data any) {
		if name == eventShellRequest {
			pending <- struct{}{}
		}
	})
	svc.useSessionStore(store, workspace)

	done := startAsk(svc, "Run a command")
	waitForShellRequest(t, pending)
	svc.Approve()
	waitForAsk(t, done)

	later := &fakeModelStream{chunks: []string{"second answer"}}
	reopened := newChatService(later, nil)
	reopened.useSessionStore(store, workspace)
	if err := reopened.Ask("What did we learn?"); err != nil {
		t.Fatalf("Ask after resume: %v", err)
	}
	if len(later.requests) != 1 {
		t.Fatalf("provider requests = %d, want 1", len(later.requests))
	}
	assertToolTraceTurn(t, later.requests[0], "Run a command", []toolTraceWant{{
		callID: "call_shell", command: `printf %s trace-one`, result: "trace-one",
	}}, "first answer", "What did we learn?")
}

func TestOpenResumesLatestSessionForWorkspace(t *testing.T) {
	store := t.TempDir()
	workspace := filepath.Join(t.TempDir(), "project")

	firstStream := &fakeModelStream{chunks: []string{"answer one"}}
	svc := newChatService(firstStream, nil)
	svc.useSessionStore(store, workspace)
	first := svc.CreateSession()
	if err := svc.Ask("First question"); err != nil {
		t.Fatalf("Ask first: %v", err)
	}

	secondStream := &fakeModelStream{chunks: []string{"answer two"}}
	svc.stream = secondStream
	second := svc.CreateSession()
	if err := svc.Ask("Second question"); err != nil {
		t.Fatalf("Ask second: %v", err)
	}
	if first.ID == second.ID {
		t.Fatal("expected distinct Session ids")
	}

	reopened := newChatService(&fakeModelStream{chunks: []string{"unused"}}, nil)
	reopened.useSessionStore(store, workspace)
	info, turns := reopened.CurrentSession()
	if info.ID != second.ID {
		t.Fatalf("resumed id = %q, want latest %q", info.ID, second.ID)
	}
	if info.Title != "Second question" {
		t.Fatalf("resumed title = %q, want Second question", info.Title)
	}
	if len(turns) != 1 || turns[0].Question != "Second question" {
		t.Fatalf("resumed Turns = %#v", turns)
	}
}

func TestSwitchSessionShowsThatSessionsTurns(t *testing.T) {
	store := t.TempDir()
	workspace := filepath.Join(t.TempDir(), "project")
	svc := newChatService(&fakeModelStream{chunks: []string{"answer a"}}, nil)
	svc.useSessionStore(store, workspace)
	a := svc.CreateSession()
	if err := svc.Ask("Question A"); err != nil {
		t.Fatalf("Ask A: %v", err)
	}

	svc.stream = &fakeModelStream{chunks: []string{"answer b"}}
	b := svc.CreateSession()
	if err := svc.Ask("Question B"); err != nil {
		t.Fatalf("Ask B: %v", err)
	}

	turns, err := svc.SwitchSession(a.ID)
	if err != nil {
		t.Fatalf("SwitchSession: %v", err)
	}
	if len(turns) != 1 || turns[0].Question != "Question A" || turns[0].Answer != "answer a" {
		t.Fatalf("switched Turns = %#v", turns)
	}
	info, current := svc.CurrentSession()
	if info.ID != a.ID {
		t.Fatalf("current id = %q, want %q", info.ID, a.ID)
	}
	if len(current) != 1 || current[0].Question != "Question A" {
		t.Fatalf("CurrentSession Turns = %#v", current)
	}
	if _, err := svc.SwitchSession(b.ID); err != nil {
		t.Fatalf("SwitchSession back: %v", err)
	}
	info, current = svc.CurrentSession()
	if info.ID != b.ID || len(current) != 1 || current[0].Question != "Question B" {
		t.Fatalf("current after switch back = %#v %#v", info, current)
	}
}

func TestFailedTurnDoesNotResumeAsFinished(t *testing.T) {
	store := t.TempDir()
	workspace := t.TempDir()
	stream := &sequencedModelStream{steps: []fakeStreamStep{
		{chunks: []string{"kept"}},
		{err: errors.New("provider down")},
	}}
	svc := newChatService(stream, nil)
	svc.useSessionStore(store, workspace)
	open := svc.CreateSession()
	if err := svc.Ask("Keep this"); err != nil {
		t.Fatalf("Ask kept: %v", err)
	}
	if err := svc.Ask("This fails"); err == nil {
		t.Fatal("expected Ask to fail")
	}

	reopened := newChatService(&fakeModelStream{chunks: []string{"unused"}}, nil)
	reopened.useSessionStore(store, workspace)
	info, turns := reopened.CurrentSession()
	if info.ID != open.ID {
		t.Fatalf("resumed id = %q, want %q", info.ID, open.ID)
	}
	if len(turns) != 1 || turns[0].Question != "Keep this" {
		t.Fatalf("resumed Turns = %#v, want only the finished Turn", turns)
	}
}

func TestCanceledTurnDoesNotResumeAsFinished(t *testing.T) {
	store := t.TempDir()
	workspace := t.TempDir()
	stream := newFakeCancelStream(
		fakeStreamCall{chunks: []string{"kept"}},
		fakeStreamCall{chunks: []string{"partial"}, waitForCancel: true},
	)
	svc := newChatService(stream, nil)
	svc.useSessionStore(store, workspace)
	open := svc.CreateSession()
	if err := svc.Ask("Keep this"); err != nil {
		t.Fatalf("Ask kept: %v", err)
	}
	cancelAskInFlight(t, svc, stream.started, "Cancel this")

	reopened := newChatService(&fakeModelStream{chunks: []string{"unused"}}, nil)
	reopened.useSessionStore(store, workspace)
	info, turns := reopened.CurrentSession()
	if info.ID != open.ID {
		t.Fatalf("resumed id = %q, want %q", info.ID, open.ID)
	}
	if len(turns) != 1 || turns[0].Question != "Keep this" || turns[0].Answer != "kept" {
		t.Fatalf("resumed Turns = %#v, want only the finished Turn", turns)
	}
}

func captureStdout(t *testing.T, fn func()) string {
	t.Helper()
	f, err := os.CreateTemp(t.TempDir(), "stdout-*")
	if err != nil {
		t.Fatalf("CreateTemp: %v", err)
	}
	old := os.Stdout
	os.Stdout = f
	defer func() { os.Stdout = old }()
	fn()
	if err := f.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	os.Stdout = old
	data, err := os.ReadFile(f.Name())
	if err != nil {
		t.Fatalf("ReadFile: %v", err)
	}
	return string(data)
}

func TestFailedCommandIsSavedLoggedAndReplayedOnResume(t *testing.T) {
	store := t.TempDir()
	workspace := t.TempDir()
	command := `printf 'command-blew-up\n' >&2; exit 3`
	stream := approveAndFinish(command)
	pending := make(chan struct{}, 1)
	svc := newChatService(stream, func(name string, _ any) {
		if name == eventShellRequest {
			pending <- struct{}{}
		}
	})
	svc.useSessionStore(store, workspace)
	open := svc.CreateSession()

	var askErr error
	stdout := captureStdout(t, func() {
		done := startAsk(svc, "Run the failing command")
		waitForShellRequest(t, pending)
		svc.Approve()
		select {
		case askErr = <-done:
		case <-time.After(2 * time.Second):
			t.Fatal("Ask did not finish after failed command")
		}
	})
	if askErr != nil {
		t.Fatalf("Ask after failed command = %v, want no error", askErr)
	}
	if !strings.Contains(stdout, "command-blew-up") || !strings.Contains(stdout, "exit status 3") {
		t.Fatalf("stdout = %q, want failed command error", stdout)
	}

	raw, err := os.ReadFile(sessionPath(store, workspace, open.ID))
	if err != nil {
		t.Fatalf("ReadFile Session: %v", err)
	}
	log := string(raw)
	for _, want := range []string{"Run the failing command", "command-blew-up", "exit status 3"} {
		if !strings.Contains(log, want) {
			t.Fatalf("Session JSONL = %s, missing %q", log, want)
		}
	}

	later := &fakeModelStream{chunks: []string{"follow-up"}}
	reopened := newChatService(later, nil)
	reopened.useSessionStore(store, workspace)
	if err := reopened.Ask("What happened?"); err != nil {
		t.Fatalf("Ask after resume: %v", err)
	}
	if len(later.requests) != 1 {
		t.Fatalf("provider requests = %d, want 1", len(later.requests))
	}
	assertToolTraceTurn(t, later.requests[0],
		"Run the failing command",
		[]toolTraceWant{{
			callID:  "call_shell",
			command: command,
			result:  "command-blew-up\n",
		}},
		"done",
		"What happened?",
	)
}

func TestMissingWorkspaceFailureIsSavedWithCommandAndError(t *testing.T) {
	store := t.TempDir()
	workspace := filepath.Join(t.TempDir(), "missing-workspace")
	command := `printf %s should-not-run`
	stream := &fakeToolStream{steps: []fakeToolStep{
		{command: command},
		{chunks: []string{"continued after fixing workspace"}},
	}}
	pending := make(chan struct{}, 1)
	svc := newChatService(stream, func(name string, _ any) {
		if name == eventShellRequest {
			pending <- struct{}{}
		}
	})
	svc.useSessionStore(store, workspace)
	open := svc.CreateSession()

	var askErr error
	stdout := captureStdout(t, func() {
		done := startAsk(svc, "Run in a missing Workspace")
		waitForShellRequest(t, pending)
		svc.Approve()
		askErr = waitForAskError(t, done)
	})
	if askErr == nil {
		t.Fatal("expected missing Workspace to fail the Tool")
	}
	if !strings.Contains(stdout, errMissingWorkspace.Error()) {
		t.Fatalf("stdout = %q, want %q", stdout, errMissingWorkspace.Error())
	}
	raw, err := os.ReadFile(sessionPath(store, workspace, open.ID))
	if err != nil {
		t.Fatalf("ReadFile Session: %v", err)
	}
	log := string(raw)
	for _, want := range []string{command, errMissingWorkspace.Error()} {
		if !strings.Contains(log, want) {
			t.Fatalf("Session JSONL = %s, missing %q", log, want)
		}
	}

	reopened := newChatService(&fakeModelStream{chunks: []string{"next"}}, nil)
	reopened.useSessionStore(store, workspace)
	_, turns := reopened.CurrentSession()
	if len(turns) != 1 || len(turns[0].Traces) != 1 || turns[0].Traces[0].Command != command || turns[0].Traces[0].Error == "" {
		t.Fatalf("resumed failed command Turns = %#v", turns)
	}
}

func TestProviderErrorIsSavedLoggedAndSessionCanContinue(t *testing.T) {
	store := t.TempDir()
	workspace := t.TempDir()
	errText := "provider status 401: invalid key"
	stream := &sequencedModelStream{steps: []fakeStreamStep{
		{err: errors.New(errText)},
		{chunks: []string{"recovered"}},
	}}
	svc := newChatService(stream, nil)
	svc.useSessionStore(store, workspace)
	open := svc.CreateSession()

	var askErr error
	stdout := captureStdout(t, func() {
		askErr = svc.Ask("Will this error?")
	})
	if askErr == nil || !strings.Contains(askErr.Error(), errText) {
		t.Fatalf("Ask error = %v, want %q", askErr, errText)
	}
	if !strings.Contains(stdout, errText) {
		t.Fatalf("stdout = %q, want %q", stdout, errText)
	}
	raw, err := os.ReadFile(sessionPath(store, workspace, open.ID))
	if err != nil {
		t.Fatalf("ReadFile Session: %v", err)
	}
	if !strings.Contains(string(raw), "Will this error?") || !strings.Contains(string(raw), errText) {
		t.Fatalf("Session JSONL = %s, want question and error response", raw)
	}

	later := &fakeModelStream{chunks: []string{"continued"}}
	reopened := newChatService(later, nil)
	reopened.useSessionStore(store, workspace)
	info, _ := reopened.CurrentSession()
	if info.ID != open.ID {
		t.Fatalf("resumed errored Session id = %q, want %q", info.ID, open.ID)
	}
	if info.Title != "Will this error?" {
		t.Fatalf("resumed errored Session title = %q, want Will this error?", info.Title)
	}
	if err := reopened.Ask("Try again"); err != nil {
		t.Fatalf("Ask after errored Session resume: %v", err)
	}
	if len(later.requests) != 1 {
		t.Fatalf("provider requests = %d, want 1", len(later.requests))
	}
	assertTurnMessages(t, later.requests[0],
		chatMessage{Role: "user", Content: "Will this error?"},
		chatMessage{Role: "user", Content: "Try again"},
	)
	raw, err = os.ReadFile(sessionPath(store, workspace, open.ID))
	if err != nil {
		t.Fatalf("ReadFile Session after continue: %v", err)
	}
	if !strings.Contains(string(raw), "continued") || !strings.Contains(string(raw), "Try again") {
		t.Fatalf("Session JSONL after continue = %s, want new finished Turn", raw)
	}
}

func TestRenameSessionUpdatesListedTitle(t *testing.T) {
	store := t.TempDir()
	workspace := filepath.Join(t.TempDir(), "project")
	svc := newChatService(&fakeModelStream{chunks: []string{"answer"}}, nil)
	svc.useSessionStore(store, workspace)
	open := svc.CreateSession()
	if err := svc.Ask("First question"); err != nil {
		t.Fatalf("Ask: %v", err)
	}

	renamed, err := svc.RenameSession(open.ID, "Clearer Session title")
	if err != nil {
		t.Fatalf("RenameSession: %v", err)
	}
	if renamed.ID != open.ID || renamed.Title != "Clearer Session title" {
		t.Fatalf("RenameSession = %#v", renamed)
	}

	listed := svc.ListSessions()
	found := false
	for _, info := range listed {
		if info.ID == open.ID {
			found = true
			if info.Title != "Clearer Session title" {
				t.Fatalf("listed title = %q, want Clearer Session title", info.Title)
			}
		}
	}
	if !found {
		t.Fatalf("ListSessions = %#v, want renamed Session", listed)
	}

	info, _ := svc.CurrentSession()
	if info.Title != "Clearer Session title" {
		t.Fatalf("CurrentSession title = %q, want Clearer Session title", info.Title)
	}

	reopened := newChatService(&fakeModelStream{chunks: []string{"unused"}}, nil)
	reopened.useSessionStore(store, workspace)
	resumed, _ := reopened.CurrentSession()
	if resumed.ID != open.ID {
		t.Fatalf("resumed id = %q, want %q", resumed.ID, open.ID)
	}
	if resumed.Title != "Clearer Session title" {
		t.Fatalf("resumed title = %q, want Clearer Session title", resumed.Title)
	}
}

func TestDeleteSessionRemovesJSONLAndListing(t *testing.T) {
	store := t.TempDir()
	workspace := filepath.Join(t.TempDir(), "project")
	svc := newChatService(&fakeModelStream{chunks: []string{"answer a"}}, nil)
	svc.useSessionStore(store, workspace)
	a := svc.CreateSession()
	if err := svc.Ask("Question A"); err != nil {
		t.Fatalf("Ask A: %v", err)
	}
	pathA := sessionPath(store, workspace, a.ID)
	if _, err := os.Stat(pathA); err != nil {
		t.Fatalf("Session JSONL missing before delete: %v", err)
	}

	svc.stream = &fakeModelStream{chunks: []string{"answer b"}}
	b := svc.CreateSession()
	if err := svc.Ask("Question B"); err != nil {
		t.Fatalf("Ask B: %v", err)
	}

	if err := svc.DeleteSession(a.ID); err != nil {
		t.Fatalf("DeleteSession: %v", err)
	}
	if _, err := os.Stat(pathA); !os.IsNotExist(err) {
		t.Fatalf("Session JSONL still present after delete: %v", err)
	}

	listed := svc.ListSessions()
	for _, info := range listed {
		if info.ID == a.ID {
			t.Fatalf("ListSessions still includes deleted Session: %#v", listed)
		}
	}
	info, turns := svc.CurrentSession()
	if info.ID != b.ID {
		t.Fatalf("current id = %q, want remaining Session %q", info.ID, b.ID)
	}
	if len(turns) != 1 || turns[0].Question != "Question B" {
		t.Fatalf("current Turns = %#v", turns)
	}

	reopened := newChatService(&fakeModelStream{chunks: []string{"unused"}}, nil)
	reopened.useSessionStore(store, workspace)
	resumed, _ := reopened.CurrentSession()
	if resumed.ID == a.ID {
		t.Fatal("deleted Session resumed after reopen")
	}
	for _, info := range reopened.ListSessions() {
		if info.ID == a.ID {
			t.Fatalf("deleted Session still listed after reopen: %#v", reopened.ListSessions())
		}
	}
}

func TestDeleteOpenSessionOpensNewEmptySession(t *testing.T) {
	store := t.TempDir()
	workspace := filepath.Join(t.TempDir(), "project")
	svc := newChatService(&fakeModelStream{chunks: []string{"answer"}}, nil)
	svc.useSessionStore(store, workspace)
	open := svc.CreateSession()
	if err := svc.Ask("Only Session"); err != nil {
		t.Fatalf("Ask: %v", err)
	}
	path := sessionPath(store, workspace, open.ID)
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("Session JSONL missing before delete: %v", err)
	}

	if err := svc.DeleteSession(open.ID); err != nil {
		t.Fatalf("DeleteSession: %v", err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("Session JSONL still present after delete: %v", err)
	}

	info, turns := svc.CurrentSession()
	if info.ID == "" || info.ID == open.ID {
		t.Fatalf("after delete open Session, current = %#v, want a new empty Session", info)
	}
	if info.Title != "" {
		t.Fatalf("new Session title = %q, want empty", info.Title)
	}
	if len(turns) != 0 {
		t.Fatalf("new Session Turns = %#v, want none", turns)
	}
	listed := svc.ListSessions()
	foundReplacement := false
	for _, item := range listed {
		if item.ID == open.ID {
			t.Fatalf("ListSessions still includes deleted Session: %#v", listed)
		}
		if item.ID == info.ID {
			foundReplacement = true
		}
	}
	if !foundReplacement {
		t.Fatalf("ListSessions = %#v, want the new empty Session", listed)
	}

	reopened := newChatService(&fakeModelStream{chunks: []string{"unused"}}, nil)
	reopened.useSessionStore(store, workspace)
	after := reopened.ListSessions()
	if len(after) != 1 {
		t.Fatalf("ListSessions after reopen = %#v, want one fresh empty Session", after)
	}
	if after[0].ID == open.ID {
		t.Fatal("deleted Session was resumed")
	}
	if after[0].ID == info.ID {
		t.Fatal("empty replacement Session was written to disk")
	}
}

func TestParallelSessionsCompleteAskWhileOtherInFlight(t *testing.T) {
	store := t.TempDir()
	workspace := filepath.Join(t.TempDir(), "project")

	gateA := make(chan struct{})
	stream := &questionRoutedStream{byQuestion: map[string]modelStream{
		"Question A": &gatedModelStream{gate: gateA, chunks: []string{"answer A"}},
		"Question B": &fakeModelStream{chunks: []string{"answer B"}},
	}}
	svc := newChatService(stream, nil)
	svc.useSessionStore(store, workspace)

	a := svc.CreateSession()
	doneA := startAsk(svc, "Question A")

	waitUntil(t, func() bool {
		for _, info := range svc.ListSessions() {
			if info.ID == a.ID && info.Busy {
				return true
			}
		}
		return false
	})

	b := svc.CreateSession()
	if err := svc.Ask("Question B"); err != nil {
		t.Fatalf("Ask B while A in flight: %v", err)
	}
	infoB, turnsB := svc.CurrentSession()
	if infoB.ID != b.ID {
		t.Fatalf("current Session = %q, want %q", infoB.ID, b.ID)
	}
	if len(turnsB) != 1 || turnsB[0].Answer != "answer B" {
		t.Fatalf("Session B Turns = %#v", turnsB)
	}

	close(gateA)
	waitForAsk(t, doneA)

	turnsA, err := svc.SwitchSession(a.ID)
	if err != nil {
		t.Fatalf("SwitchSession A: %v", err)
	}
	if len(turnsA) != 1 || turnsA[0].Question != "Question A" || turnsA[0].Answer != "answer A" {
		t.Fatalf("Session A Turns = %#v", turnsA)
	}
	for _, info := range svc.ListSessions() {
		if info.Busy {
			t.Fatalf("ListSessions still Busy after both finished: %#v", info)
		}
	}
}

func TestApproveRejectCancelTargetOwningSession(t *testing.T) {
	store := t.TempDir()
	workspace := t.TempDir()

	stream := &questionRoutedStream{byQuestion: map[string]modelStream{
		"Run on A": &fakeToolStream{steps: []fakeToolStep{
			{command: `printf %s from-a`},
			{chunks: []string{"done A"}},
		}},
		"Run on B": &fakeToolStream{steps: []fakeToolStep{
			{command: `printf %s from-b`},
			{chunks: []string{"done B"}},
		}},
	}}
	pendingA := make(chan struct{}, 1)
	pendingB := make(chan struct{}, 1)
	svc := newChatService(stream, func(name string, data any) {
		if name != eventShellRequest {
			return
		}
		ev, _ := data.(shellRequestEvent)
		switch ev.Command {
		case `printf %s from-a`:
			pendingA <- struct{}{}
		case `printf %s from-b`:
			pendingB <- struct{}{}
		}
	})
	svc.useSessionStore(store, workspace)

	a := svc.CreateSession()
	doneA := startAsk(svc, "Run on A")
	waitForShellRequest(t, pendingA)
	assertSessionFlags(t, svc, a.ID, true, `printf %s from-a`)

	b := svc.CreateSession()
	doneB := startAsk(svc, "Run on B")
	waitForShellRequest(t, pendingB)

	// Approve while B is open must not clear A's pending command.
	svc.Approve()
	waitForAsk(t, doneB)
	infoB, turnsB := svc.CurrentSession()
	if infoB.ID != b.ID || len(turnsB) != 1 || turnsB[0].Answer != "done B" {
		t.Fatalf("Session B after Approve = %#v %#v", infoB, turnsB)
	}
	assertSessionFlags(t, svc, a.ID, true, `printf %s from-a`)
	assertSessionFlags(t, svc, b.ID, false, "")

	if _, err := svc.SwitchSession(a.ID); err != nil {
		t.Fatalf("SwitchSession A: %v", err)
	}
	svc.Reject()
	waitForAsk(t, doneA)
	_, turnsA := svc.CurrentSession()
	if len(turnsA) != 1 || turnsA[0].Answer != "done A" || len(turnsA[0].Traces) != 1 || turnsA[0].Traces[0].Approved {
		t.Fatalf("Session A after Reject = %#v", turnsA)
	}

	// Cancel targets only the open Session.
	busy := svc.CreateSession()
	gate := make(chan struct{})
	stream.mu.Lock()
	stream.byQuestion["Stay busy"] = &gatedModelStream{gate: gate, chunks: []string{"later"}}
	stream.mu.Unlock()
	doneBusy := startAsk(svc, "Stay busy")
	waitUntil(t, func() bool {
		for _, info := range svc.ListSessions() {
			if info.ID == busy.ID && info.Busy {
				return true
			}
		}
		return false
	})
	open := svc.CreateSession()
	cancelStream := newFakeCancelStream(fakeStreamCall{waitForCancel: true})
	stream.mu.Lock()
	stream.byQuestion["Cancel me"] = cancelStream
	stream.mu.Unlock()
	doneCancel := startAsk(svc, "Cancel me")
	waitForStreamStart(t, cancelStream.started)
	svc.Cancel()
	waitForAsk(t, doneCancel)
	assertSessionFlags(t, svc, busy.ID, true, "")
	assertSessionFlags(t, svc, open.ID, false, "")
	close(gate)
	waitForAsk(t, doneBusy)
}

func TestCancelTurnNumbersAreScopedPerOpenSession(t *testing.T) {
	store := t.TempDir()
	workspace := filepath.Join(t.TempDir(), "project")
	gateA := make(chan struct{})
	gateB := make(chan struct{})
	stream := &questionRoutedStream{byQuestion: map[string]modelStream{
		"Stay on A": &gatedModelStream{gate: gateA, chunks: []string{"done A"}},
		"Stay on B": &gatedModelStream{gate: gateB, chunks: []string{"done B"}},
	}}
	svc := newChatService(stream, nil)
	svc.useSessionStore(store, workspace)

	a := svc.CreateSession()
	doneA := make(chan error, 1)
	go func() { doneA <- svc.AskTurn("Stay on A", 1) }()
	waitUntil(t, func() bool {
		for _, info := range svc.ListSessions() {
			if info.ID == a.ID && info.Busy {
				return true
			}
		}
		return false
	})

	b := svc.CreateSession()
	doneB := make(chan error, 1)
	go func() { doneB <- svc.AskTurn("Stay on B", 1) }()
	waitUntil(t, func() bool {
		for _, info := range svc.ListSessions() {
			if info.ID == b.ID && info.Busy {
				return true
			}
		}
		return false
	})

	if !svc.CancelTurn(1) {
		t.Fatal("CancelTurn(1) on open Session B should cancel B")
	}
	waitForAsk(t, doneB)
	assertSessionFlags(t, svc, a.ID, true, "")
	assertSessionFlags(t, svc, b.ID, false, "")

	if _, err := svc.SwitchSession(a.ID); err != nil {
		t.Fatalf("SwitchSession A: %v", err)
	}
	if !svc.CancelTurn(1) {
		t.Fatal("CancelTurn(1) on open Session A should cancel A")
	}
	waitForAsk(t, doneA)
	assertSessionFlags(t, svc, a.ID, false, "")

	close(gateA)
	close(gateB)
}

func TestInactiveSessionReportsPendingCommandForPanel(t *testing.T) {
	store := t.TempDir()
	workspace := t.TempDir()
	stream := &questionRoutedStream{byQuestion: map[string]modelStream{
		"Need approval": &fakeToolStream{steps: []fakeToolStep{
			{command: `printf %s wait`},
			{chunks: []string{"after"}},
		}},
	}}
	pending := make(chan struct{}, 1)
	svc := newChatService(stream, func(name string, data any) {
		if name == eventShellRequest {
			pending <- struct{}{}
		}
	})
	svc.useSessionStore(store, workspace)

	a := svc.CreateSession()
	done := startAsk(svc, "Need approval")
	waitForShellRequest(t, pending)

	b := svc.CreateSession()
	if b.ID == a.ID {
		t.Fatal("expected a distinct open Session")
	}
	assertSessionFlags(t, svc, a.ID, true, `printf %s wait`)
	current, _ := svc.CurrentSession()
	if current.ID != b.ID {
		t.Fatalf("current = %q, want open Session %q", current.ID, b.ID)
	}
	if current.PendingCommand != "" {
		t.Fatal("open Session without a shell wait must not report PendingCommand")
	}

	if _, err := svc.SwitchSession(a.ID); err != nil {
		t.Fatalf("SwitchSession: %v", err)
	}
	open, turns := svc.CurrentSession()
	if open.PendingCommand != `printf %s wait` {
		t.Fatalf("after switch PendingCommand = %q", open.PendingCommand)
	}
	if len(turns) != 1 || turns[0].Question != "Need approval" {
		t.Fatalf("in-flight Turns after switch = %#v", turns)
	}
	svc.Approve()
	waitForAsk(t, done)
}

func TestSessionAskCancelApproveRejectStillWork(t *testing.T) {
	store := t.TempDir()
	workspace := t.TempDir()
	stream := &fakeToolStream{steps: []fakeToolStep{
		{command: `printf %s ok`},
		{chunks: []string{"approved"}},
	}}
	pending := make(chan struct{}, 1)
	svc := newChatService(stream, func(name string, data any) {
		if name == eventShellRequest {
			pending <- struct{}{}
		}
	})
	svc.useSessionStore(store, workspace)

	done := startAsk(svc, "Please run")
	waitForShellRequest(t, pending)
	svc.Approve()
	waitForAsk(t, done)
	_, turns := svc.CurrentSession()
	if len(turns) != 1 || turns[0].Answer != "approved" || len(turns[0].Traces) != 1 || !turns[0].Traces[0].Approved {
		t.Fatalf("Turns after Approve = %#v", turns)
	}

	rejectStream := &fakeToolStream{steps: []fakeToolStep{
		{command: `printf %s no`},
		{chunks: []string{"rejected path"}},
	}}
	svc.stream = rejectStream
	pending = make(chan struct{}, 1)
	svc.emit = func(name string, data any) {
		if name == eventShellRequest {
			pending <- struct{}{}
		}
	}
	done = startAsk(svc, "Please skip")
	waitForShellRequest(t, pending)
	svc.Reject()
	waitForAsk(t, done)

	cancelStream := newFakeCancelStream(fakeStreamCall{waitForCancel: true})
	svc.stream = cancelStream
	cancelAskInFlight(t, svc, cancelStream.started, "Stop this")
	_, turns = svc.CurrentSession()
	if len(turns) != 2 {
		t.Fatalf("finished Turns after cancel = %d, want 2", len(turns))
	}
}

func TestSetWorkspaceKeepsInFlightSessionAppendOnFinish(t *testing.T) {
	store := t.TempDir()
	workspaceA := filepath.Join(t.TempDir(), "project-a")
	workspaceB := filepath.Join(t.TempDir(), "project-b")

	gateA := make(chan struct{})
	stream := &questionRoutedStream{byQuestion: map[string]modelStream{
		"Question in A": &gatedModelStream{gate: gateA, chunks: []string{"answer A"}},
	}}
	svc := newChatService(stream, nil)
	svc.useSessionStore(store, workspaceA)
	sessionA := svc.CreateSession()
	doneA := startAsk(svc, "Question in A")

	waitUntil(t, func() bool {
		for _, info := range svc.ListSessions() {
			if info.ID == sessionA.ID && info.Busy {
				return true
			}
		}
		return false
	})

	infoB, _, err := svc.SetWorkspace(workspaceB)
	if err != nil {
		t.Fatalf("SetWorkspace B: %v", err)
	}
	if infoB.ID == sessionA.ID {
		t.Fatal("Workspace B opened Session A")
	}

	close(gateA)
	waitForAsk(t, doneA)

	pathA := sessionPath(store, workspaceA, sessionA.ID)
	if _, err := os.Stat(pathA); err != nil {
		t.Fatalf("Session A JSONL missing after finish across Workspace change: %v", err)
	}
	pathB := sessionPath(store, workspaceB, sessionA.ID)
	if _, err := os.Stat(pathB); !os.IsNotExist(err) {
		t.Fatalf("Session A must not write under Workspace B: %v", err)
	}

	backA, turnsA, err := svc.SetWorkspace(workspaceA)
	if err != nil {
		t.Fatalf("SetWorkspace A: %v", err)
	}
	if backA.ID != sessionA.ID {
		t.Fatalf("resumed A id = %q, want %q", backA.ID, sessionA.ID)
	}
	if len(turnsA) != 1 || turnsA[0].Question != "Question in A" || turnsA[0].Answer != "answer A" {
		t.Fatalf("Turns after switch back to A = %#v", turnsA)
	}
}

func TestAppendFailureDoesNotMarkSessionPersisted(t *testing.T) {
	workspace := filepath.Join(t.TempDir(), "project")
	blockedRoot := filepath.Join(t.TempDir(), "not-a-dir")
	if err := os.WriteFile(blockedRoot, []byte("block"), 0o644); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}

	svc := newChatService(&fakeModelStream{chunks: []string{"answer"}}, nil)
	svc.useSessionStore(blockedRoot, workspace)
	open := svc.CreateSession()
	err := svc.Ask("Will this save?")
	if err == nil {
		t.Fatal("expected append failure to surface from Ask")
	}
	listed := svc.ListSessions()
	found := false
	for _, info := range listed {
		if info.ID == open.ID {
			found = true
		}
	}
	if !found {
		t.Fatalf("ListSessions = %#v, want in-memory Session after failed append", listed)
	}
	svc.mu.Lock()
	entry := svc.sessions[open.ID]
	persisted := entry != nil && entry.Persisted
	svc.mu.Unlock()
	if persisted {
		t.Fatal("Persisted must stay false when appendSessionTurn fails")
	}
	if _, statErr := os.Stat(sessionPath(blockedRoot, workspace, open.ID)); statErr == nil {
		t.Fatal("unexpected Session file after failed append")
	}
}

func TestAnswerEventsIncludeSessionID(t *testing.T) {
	store := t.TempDir()
	workspace := filepath.Join(t.TempDir(), "project")
	var chunkEv answerChunkEvent
	var doneEv answerDoneEvent
	svc := newChatService(&fakeModelStream{chunks: []string{"Hi"}}, func(name string, data any) {
		switch name {
		case eventAnswerChunk:
			chunkEv, _ = data.(answerChunkEvent)
		case eventAnswerDone:
			doneEv, _ = data.(answerDoneEvent)
		}
	})
	svc.useSessionStore(store, workspace)
	open := svc.CreateSession()
	if err := svc.Ask("Hello?"); err != nil {
		t.Fatalf("Ask: %v", err)
	}
	if chunkEv.SessionID != open.ID || chunkEv.Chunk != "Hi" {
		t.Fatalf("answer-chunk = %#v, want session %q chunk Hi", chunkEv, open.ID)
	}
	if doneEv.SessionID != open.ID {
		t.Fatalf("answer-done = %#v, want session %q", doneEv, open.ID)
	}
}

func TestCreateSessionKeepsPriorEmptySessionListed(t *testing.T) {
	store := t.TempDir()
	workspace := filepath.Join(t.TempDir(), "project")
	svc := newChatService(&fakeModelStream{chunks: []string{"unused"}}, nil)
	svc.useSessionStore(store, workspace)

	first := svc.CreateSession()
	second := svc.CreateSession()
	if first.ID == second.ID {
		t.Fatal("expected distinct Session ids")
	}
	listed := svc.ListSessions()
	ids := map[string]bool{}
	for _, info := range listed {
		ids[info.ID] = true
	}
	if !ids[first.ID] || !ids[second.ID] {
		t.Fatalf("ListSessions = %#v, want both empty Sessions", listed)
	}
	current, turns := svc.CurrentSession()
	if current.ID != second.ID || len(turns) != 0 {
		t.Fatalf("current = %#v %#v, want open empty Session %q", current, turns, second.ID)
	}
}

func TestSetWorkspaceOpensLatestOrEmptyAndKeepsOtherWorkspaceSessions(t *testing.T) {
	store := t.TempDir()
	workspaceA := filepath.Join(t.TempDir(), "project-a")
	workspaceB := filepath.Join(t.TempDir(), "project-b")

	svc := newChatService(&fakeModelStream{chunks: []string{"answer a"}}, nil)
	svc.useSessionStore(store, workspaceA)
	sessionA := svc.CreateSession()
	if err := svc.Ask("Question in A"); err != nil {
		t.Fatalf("Ask in A: %v", err)
	}

	infoB, turnsB, err := svc.SetWorkspace(workspaceB)
	if err != nil {
		t.Fatalf("SetWorkspace B: %v", err)
	}
	if infoB.ID == "" || infoB.ID == sessionA.ID {
		t.Fatalf("empty Workspace B Session = %#v, want a new empty Session", infoB)
	}
	if len(turnsB) != 0 {
		t.Fatalf("Workspace B Turns = %#v, want none", turnsB)
	}
	listedB := svc.ListSessions()
	foundEmptyB := false
	for _, item := range listedB {
		if item.ID == sessionA.ID {
			t.Fatal("ListSessions for B included a Session from Workspace A")
		}
		if item.ID == infoB.ID {
			foundEmptyB = true
		}
	}
	if !foundEmptyB {
		t.Fatalf("ListSessions in B = %#v, want empty Session %q", listedB, infoB.ID)
	}

	svc.stream = &fakeModelStream{chunks: []string{"answer b"}}
	sessionB := svc.CreateSession()
	if err := svc.Ask("Question in B"); err != nil {
		t.Fatalf("Ask in B: %v", err)
	}

	svc.stream = &fakeModelStream{chunks: []string{"answer a2"}}
	olderA, _, err := svc.SetWorkspace(workspaceA)
	if err != nil {
		t.Fatalf("SetWorkspace back to A: %v", err)
	}
	if olderA.ID != sessionA.ID {
		t.Fatalf("resumed A id = %q, want latest %q", olderA.ID, sessionA.ID)
	}
	infoA, turnsA := svc.CurrentSession()
	if infoA.ID != sessionA.ID || infoA.Title != "Question in A" {
		t.Fatalf("CurrentSession in A = %#v, want Session A", infoA)
	}
	if len(turnsA) != 1 || turnsA[0].Question != "Question in A" || turnsA[0].Answer != "answer a" {
		t.Fatalf("Turns in A = %#v", turnsA)
	}
	listedA := svc.ListSessions()
	foundA := false
	for _, item := range listedA {
		if item.ID == sessionB.ID {
			t.Fatal("ListSessions for A included a Session from Workspace B")
		}
		if item.ID == sessionA.ID {
			foundA = true
		}
	}
	if !foundA {
		t.Fatalf("ListSessions in A = %#v, want Session A", listedA)
	}

	backB, turnsBackB, err := svc.SetWorkspace(workspaceB)
	if err != nil {
		t.Fatalf("SetWorkspace B again: %v", err)
	}
	if backB.ID != sessionB.ID {
		t.Fatalf("resumed B id = %q, want %q", backB.ID, sessionB.ID)
	}
	if len(turnsBackB) != 1 || turnsBackB[0].Question != "Question in B" {
		t.Fatalf("Turns back in B = %#v", turnsBackB)
	}
	listedBackB := svc.ListSessions()
	foundB := false
	for _, item := range listedBackB {
		if item.ID == sessionA.ID {
			t.Fatal("ListSessions back in B included Session A")
		}
		if item.ID == sessionB.ID {
			foundB = true
		}
	}
	if !foundB {
		t.Fatalf("ListSessions back in B = %#v, want Session B", listedBackB)
	}
}

func assertSessionFlags(t *testing.T, svc *ChatService, id string, busy bool, pending string) {
	t.Helper()
	for _, info := range svc.ListSessions() {
		if info.ID != id {
			continue
		}
		if info.Busy != busy {
			t.Fatalf("Session %s Busy = %v, want %v", id, info.Busy, busy)
		}
		if info.PendingCommand != pending {
			t.Fatalf("Session %s PendingCommand = %q, want %q", id, info.PendingCommand, pending)
		}
		return
	}
	t.Fatalf("Session %s missing from ListSessions", id)
}

func waitUntil(t *testing.T, ready func() bool) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if ready() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("condition not met")
}

func lastUserContent(messages []chatMessage) string {
	for i := len(messages) - 1; i >= 0; i-- {
		if messages[i].Role == "user" {
			return messages[i].Content
		}
	}
	return ""
}

type questionRoutedStream struct {
	mu         sync.Mutex
	byQuestion map[string]modelStream
}

func (s *questionRoutedStream) Stream(ctx context.Context, messages []chatMessage, onChunk func(string) error, onReasoning func(string) error) (modelTurn, error) {
	q := lastUserContent(messages)
	s.mu.Lock()
	stream := s.byQuestion[q]
	s.mu.Unlock()
	if stream == nil {
		return modelTurn{}, errors.New("no stream for question: " + q)
	}
	return stream.Stream(ctx, messages, onChunk, onReasoning)
}

type gatedModelStream struct {
	gate     chan struct{}
	chunks   []string
	requests [][]chatMessage
}

func (s *gatedModelStream) Stream(ctx context.Context, messages []chatMessage, onChunk func(string) error, onReasoning func(string) error) (modelTurn, error) {
	copied := append([]chatMessage(nil), messages...)
	s.requests = append(s.requests, copied)
	select {
	case <-s.gate:
	case <-ctx.Done():
		return modelTurn{}, ctx.Err()
	}
	for _, chunk := range s.chunks {
		if err := onChunk(chunk); err != nil {
			return modelTurn{}, err
		}
	}
	return modelTurn{}, nil
}
