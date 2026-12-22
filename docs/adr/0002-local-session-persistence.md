# Store local Sessions as versioned JSONL under the XDG data home

Local Sessions persist as append-only, versioned JSONL files at `~/.local/share/harness/sessions/<workspace>/<session-id>.jsonl`, scoped by Workspace. That layout keeps each Session a single readable artifact on disk, matches how Turns and Tool traces accrue over time, and stays independent of the Wails/Vue runtime. Cloud Sessions are a separate store; the Sessions panel lists both, but cloud storage is decided later and must not share this local path.
