# Aurora theme contract

Schema v1 and its example define optional mode (`system` by default) and hex
overrides for allowlisted semantic colors. Unknown fields/tokens and CSS,
selectors, or URLs are invalid; absent/unsupported input falls back to Aurora.

The Studio frontend now loads this contract itself: `application/theme-service.ts`
validates it without dependencies, resolves `system` against
`prefers-color-scheme`, applies the mode and overrides as CSS custom properties,
and persists the result in `localStorage` (`pandorx.studio.theme`). The Ajustes
screen (`ui/SettingsModal.tsx`) offers the mode selector, per-token color inputs
and a reset action.

There is still no IPC for theme preferences and the harness does not send
overrides; everything stays local to the webview.
