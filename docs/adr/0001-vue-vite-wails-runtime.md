# Serve a Vue chat window through the Wails runtime

The Greeting proof of concept served static HTML and vendored htmx from a Go handler, with no JavaScript build. That architecture cannot host the chat window: the frontend is Vue, shadcn, and Tailwind, built with Vite, and the Wails window loads that static bundle from the embedded `frontend/dist` output.

The window still uses Wails v3, the cobra CLI, and viper config. The Vue/Vite frontend talks to an in-process Go chat backend. That backend posts an OpenAI-compatible streaming chat completions request and streams answer text through the Wails runtime: a bound ask method plus Wails events for answer chunks, completion, and provider errors.

The cost is giving up the recorded htmx, vendored-script, no-JS-build architecture from the Greeting proof of concept.
