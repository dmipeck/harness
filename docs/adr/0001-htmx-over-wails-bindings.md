# Serve UI fragments from Go over htmx, not Wails bindings

Wails v3 apps normally expose Go methods to the frontend through generated JS bindings, but this app drives its UI with htmx instead: the frontend is static HTML plus a vendored `htmx.min.js`, and a Go `http.Handler` mounted as the Wails v3 `AssetOptions.Handler` answers `GET /greeting` with an HTML fragment while serving the rest of the embedded `frontend/` directory.

Markup stays on the server, there is no JS build toolchain or npm step, htmx is vendored so the app works offline, and the handler is testable with `httptest` without a display. The cost is giving up Wails' type-safe bindings for this UI, which is acceptable for a server-rendered htmx frontend.
