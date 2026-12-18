# Studio Wails PoC

Wails v3.0.0 desktop shell with React and TypeScript. This isolated prototype
contains no Studio UI, backend services, IPC, sockets, or task mocks.

Use bun 1.4.5 for the frontend. `bun install` creates `bun.lock` for
reproducible installation; `bun run build` runs `tsc && vite build`.

See [the reproducible verification report](../../docs/experiments/studio-wails-poc.md)
for setup requirements, commands, observed results, and platform limitations.
