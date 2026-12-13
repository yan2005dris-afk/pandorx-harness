# Studio Wails PoC

Wails v3.0.0 desktop shell with React and TypeScript. This isolated prototype
contains no Studio UI, backend services, IPC, sockets, or task mocks.

Use pnpm 12.26.0 for the frontend. The source PR installs dependencies without
creating a lockfile; the stacked lockfile PR adds reproducible installation.

See [the reproducible verification report](../../docs/experiments/studio-wails-poc.md)
for setup requirements, commands, observed results, and platform limitations.
