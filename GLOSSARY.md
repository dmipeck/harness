# Harness

The Wails chat window and its domain language.

## Language

**Harness**:
The Wails chat window.

**Session**:
A saved conversation for one Workspace.
_Avoid_: chat history, conversation, thread

**Skill**:
A reusable instruction bundle in a directory containing a `SKILL.md` file that follows the Agent Skills spec, loadable by the user or the model into a Turn.
_Avoid_: prompt, capability, command

**Skill command**:
A `/name` token in a question that loads a Skill into that Turn.
_Avoid_: slash command, prompt

**Skill picker**:
The composer dropdown that lists matching Skills while a Skill command is being typed.

**Skill catalog**:
The list of Skills given to the model in the system prompt so it can activate them during a Turn.

**Subagent**:
A fresh-context helper the model starts with the `subagent` Tool to run a self-contained task; it works with the same Tools and replies with one final answer.
_Avoid_: sub-agent, child agent, worker, delegate, task agent

**Subagent session**:
The saved transcript of one Subagent, kept in its own file beside Session files and referenced by its `subagent` Tool trace; it is never listed as a Session.
_Avoid_: child session, sub-session, agent log

**Subagent view**:
The read-only tab in the session window showing one Subagent's full transcript, opened from its `subagent` Tool trace.
_Avoid_: subagent panel, detail tab, subagent drawer

**Tool**:
A host capability the model may request during a Turn. The Tools are `shell`, `skill`, and `subagent`.
_Avoid_: function, action

**Tool trace**:
The record of one Tool request on a Turn: for `shell`, the command, whether it was approved, rejected, or approved by YOLO mode, and any capped output; for `skill`, the Skill that was loaded; for `subagent`, the prompt, the final answer, and a reference to the Subagent session.
_Avoid_: tool call, shell result, command log

**Turn**:
One question and its answer in a Session, including any Tool traces from that answer.
_Avoid_: message, request

**Reasoning**:
The model's thinking content streamed beside an answer or Tool request. Harness displays it in collapsed blocks and passes it back to the provider on later requests.
_Avoid_: chain of thought, thinking trace, thought

**Workspace**:
The host directory that is the Tool's working directory and the project root ceiling for Skill discovery and AGENTS.md.

**YOLO mode**:
The window setting under which every `shell` Tool request runs without a user decision.
_Avoid_: auto-approve, auto-approval
