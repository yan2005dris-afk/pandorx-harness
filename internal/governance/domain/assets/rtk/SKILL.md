---
name: rtk
description: Use Rust Token Killer to reduce verbose command output when the optional rtk executable is available.
---

# RTK

Use RTK for supported commands that produce long output, such as `rtk git status`
or `rtk go test ./...`. Run the underlying command directly when you need its
complete output, including exact failure logs or reproducible test evidence.

Check availability with `rtk --version` and `rtk gain`. If RTK is unavailable,
run the original command directly. The executable is optional. Installation
instructions are in the [RTK documentation](https://www.rtk-ai.app/docs/getting-started/installation/).
