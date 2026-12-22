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

**Tool trace**:
The record of one Tool request on a Turn: the command, whether it was approved or rejected, and any capped output.
_Avoid_: tool call, shell result, command log

**Turn**:
One question and its answer in a Session, including any Tool traces from that answer.
_Avoid_: message, request

**Reasoning**:
The model's thinking content streamed beside an answer or Tool request. Harness displays it in collapsed blocks and passes it back to the provider on later requests.
_Avoid_: chain of thought, thinking trace, thought

**Workspace**:
The host directory that is the Tool's working directory.
