# Screenshot evidence

UI changes ship with before/after screenshots embedded in the PR body's Evidence section.

Capture them from the mocked demo app — no Wails window and no manually started dev server:

```sh
cd cmd/harness/frontend
npm run screenshots                # every seeded state
npm run screenshots -- pending     # only states whose name contains "pending"
```

PNGs land in `cmd/harness/frontend/screenshots/` (gitignored); set `ARTIFACT_DIR` to write them elsewhere.

The script serves the demo app itself, renders each seeded state listed in `scripts/capture-screenshots.mjs` in headless Chromium, and exits non-zero on failure. It finds Chromium on `PATH` (the Nix devShell provides it) or uses `CHROME_PATH`.

To capture a new state, add a seed mode to the demo app and a matching entry to the state list in the capture script.
