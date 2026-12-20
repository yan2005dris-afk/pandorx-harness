# Go style

- Keep functions short and single-purpose; return errors wrapped with context.
- Declare interfaces where they are consumed; accept interfaces, return structs.
- Table-driven tests with `t.Run`; hand-rolled fakes, no mock frameworks.
- Always build and test with `CGO_ENABLED=0`.
