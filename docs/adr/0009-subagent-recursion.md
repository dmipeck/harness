# Let Subagents recurse up to a configurable `subagent.max_depth`

A Subagent may request the `subagent` Tool like any other Tool, up to a depth limit read from the config key `subagent.max_depth` (env `HARNESS_SUBAGENT_MAX_DEPTH`, no CLI flag — the same shape as `skills.max_depth`). Positive values cap nesting, counting the Turn's model as depth 0; `0` means no limit and is a deliberate, supported setting; negative values are rejected at config load. At the cap the `subagent` Tool is left out of that Subagent's tool schema rather than offered and rejected, so the model never asks for a delegation it cannot have.

Recursion is allowed rather than capped at one level because delegating a delegation is the natural extension of context offload, the depth cap costs nothing when it is not needed, and a user who wants unbounded nesting can have it. Each nested Subagent keeps its own Subagent session, and the depth limit is the only structural bound on the tree.
