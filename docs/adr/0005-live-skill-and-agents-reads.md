# Read Skills and AGENTS.md live instead of snapshotting into Sessions

A Skill's `SKILL.md` body and the Workspace's AGENTS.md tiers are read from disk whenever a provider request is built or a Skill is activated, not stored inside Session JSONL; a Turn records only the raw question and the names of any Skills it used. Sessions stay readable, and edits to local instructions and Skills take effect on the next Turn without migration.

The cost is that replaying an old Session uses the current files: a deleted Skill degrades to literal text for a Skill command or an unavailable tool result for a model activation.
