# Harness

The Wails chat window and its domain language.

## Language

**Harness**:
The Wails chat window.

**Session**:
A saved conversation for one Workspace.
_Avoid_: chat history, conversation, thread

**Skill**:
A directory containing a `SKILL.md` file that follows the Agent Skills spec.

**Skill command**:
The `/name` token typed at the start of a question to activate a Skill for that Turn.
_Avoid_: slash command, prompt

**Skill picker**:
The composer dropdown that lists matching Skills while a Skill command is being typed.

**Skill catalog**:
The model-facing list of Skills. Not in v1; only the user activates a Skill through a Skill command.

**Tool**:
A host capability the model may request during a Turn. The v1 Tool is `shell`.

**Tool trace**:
The record of one Tool request on a Turn: the command, whether it was approved or rejected, and any capped output.
_Avoid_: tool call, shell result, command log

**Turn**:
One question and its answer in a Session, including any Tool traces from that answer.
_Avoid_: message, request

**Workspace**:
The host directory that is the Tool's working directory and the project root ceiling for Skill discovery and AGENTS.md.
