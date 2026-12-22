# Give the model an auto-approved `skill` Tool beside `shell`

The model activates Skills through a dedicated `skill` Tool that returns a Skill's `SKILL.md` body and base directory without asking the user, while every `shell` command stays approval-gated. The Agent Skills spec's experimental `allowed-tools` frontmatter is ignored so no Skill can pre-approve shell commands.

Letting the model read a `SKILL.md` through `shell` would bury activation under an approval prompt, and a general file-read Tool would widen the auto-approved read surface beyond Skills. Skills marked `disable-model-invocation: true` stay hidden from the Skill catalog and rejected by the Tool, but remain usable through a Skill command.
