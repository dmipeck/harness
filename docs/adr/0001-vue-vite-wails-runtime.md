# Serve a Vue chat window through the Wails runtime

The Greeting proof of concept served static HTML and vendored htmx from a Go handler, with no JavaScript build. That architecture cannot host the chat window: the frontend is Vue, shadcn, and Tailwind, built with Vite, and the Wails window loads that static bundle from the embedded `frontend/dist` output.

The window still uses Wails v3, the cobra CLI, and viper config. The in-process Go chat backend will stream answer text through the Wails runtime: a bound ask method plus Wails events for answer chunks, completion, and provider errors. This slice records that architecture and ships the chat shell; the chat handler and provider call land in the following tickets.

The cost is giving up the recorded htmx, vendored-script, no-JS-build architecture from the Greeting proof of concept.
