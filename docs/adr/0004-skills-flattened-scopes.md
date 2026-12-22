# Load Skills from three scopes under flattened names

Harness discovers Skills recursively from the Workspace's `.agents/skills/`, the harness config's `skills/`, and the shared user `~/.agents/skills/` (depth configurable via `skills.max_depth`, default 4), and addresses each by its frontmatter `name` rather than its path, flattening the namespace directories the shared roots use. Workspace Skills shadow harness config Skills, which shadow shared user Skills; shadowed duplicates are logged to stderr and ignored.

Flattening matches how users type Skill commands (`/grill-with-docs`, not `/mattpocock/grill-with-docs`) at the cost of resolving cross-namespace collisions by precedence alone.
