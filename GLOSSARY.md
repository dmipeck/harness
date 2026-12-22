# Harness

The Wails chat window and its domain language.

## Language

**Harness**:
The Wails chat window.

**Session**:
A saved conversation for one Workspace.
_Avoid_: chat history, conversation, thread

**Tool**:
A host capability the model may request during a Turn. The v1 Tool is `shell`.

**Turn**:
One question and its answer in a Session, including any Tool traces from that answer.
_Avoid_: message, request

**Workspace**:
The host directory that is the Tool's working directory.
