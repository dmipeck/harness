# Let the user opt every shell Tool request out of the approval gate

YOLO mode is an opt-in, in-memory window setting that approves every `shell` Tool request without a decision, amending the approval-gating stance of [ADR-0006](./0006-auto-approved-skill-tool.md). A user who trusts a Workspace should not pay a click per command; the setting resets to off on launch, has no config or environment key, and no Skill can turn it on, so a fresh window always asks.

"Auto-approval" names a different, unimplemented feature — a secondary model approving Tools on the user's behalf — so this decision, its markers, and its session field are named YOLO mode instead.
