# Informe reproducible: Studio Wails PoC

Fecha: 2026-12-12. Alcance: shell Wails v3.0.0 con React/TypeScript; sin UI funcional de Studio, backend, IPC, sockets, eventos ni mocks. Las verificaciones se realizaron en el worktree de esta tarea; no se instalaron paquetes del sistema ni se usó `sudo`.

## Entorno, dependencias y licencias

| Componente | Versión / resultado | Licencia y fuente |
|---|---|---|
| SO / arquitectura | Fedora Linux 45 Workstation, Linux amd64 (`x86_64`), Hyprland/Wayland | [Fedora 45](https://docs.fedoraproject.org/en-US/fedora/f45/) |
| Wails CLI / Go module | `v3.0.0` | MIT, [LICENSE v3.0.0](https://github.com/wailsapp/wails/blob/v3.0.0/LICENSE) |
| Go | `go1.27.5-X:nodwarf5` (módulo `go 1.26.0`) | BSD-3-Clause, [Go LICENSE](https://go.dev/LICENSE) |
| Node.js / pnpm | `v26.14.0` / `12.26.0` | MIT, [Node LICENSE](https://github.com/nodejs/node/blob/v26.14.0/LICENSE); MIT, [pnpm LICENSE](https://github.com/pnpm/pnpm/blob/v12.26.0/LICENSE) |
| React / React DOM | `18.2.0` / `18.2.0` | MIT, [React](https://www.npmjs.com/package/react/v/18.2.0), [React DOM](https://www.npmjs.com/package/react-dom/v/18.2.0) |
| @types/react / @types/react-dom | `18.2.43` / `18.2.17` | MIT, [@types/react](https://www.npmjs.com/package/@types/react/v/18.2.43), [@types/react-dom](https://www.npmjs.com/package/@types/react-dom/v/18.2.17) |
| Vite / @vitejs/plugin-react | `8.2.4` / `6.0.0` | MIT, [Vite](https://www.npmjs.com/package/vite/v/8.2.4), [plugin](https://www.npmjs.com/package/@vitejs/plugin-react/v/6.0.0) |
| TypeScript | `5.2.2` | Apache-2.0, [TypeScript LICENSE](https://github.com/microsoft/TypeScript/blob/v5.2.2/LICENSE.txt) |
| Código del repositorio | `experiments/studio-wails-poc/` | Apache-2.0, [LICENSE del repositorio](../../LICENSE) |

Las versiones directas están fijadas exactamente en `frontend/package.json`; `pnpm-lock.yaml` fija las versiones transitivas y sus integridades, y Go fija Wails y módulos indirectos en `go.mod`/`go.sum`. La instalación congelada se validó con pnpm `12.26.0`. El lockfile ocupa 802 líneas; por eso se publica en un segundo PR apilado sobre el PR del PoC.

Para el build Linux, `wails3 doctor` señaló como ausentes GCC C++, GTK4 y WebKitGTK 6.0. `pkg-config` tampoco encontró `glib-2.0`, `gobject-2.0`, `gio-unix-2.0` ni `libsoup-3.0`. El comando que el doctor indica para instalar las dependencias en Fedora (no ejecutado) es:

```sh
sudo dnf install gcc-c++ gtk4-devel webkitgtk6.0-devel
```

`gcc --version` sí respondió con GCC 16.2.1, aunque el doctor marcó `gcc` como no instalado y recomendó `gcc-c++`; no se intentó resolver esa diferencia instalando paquetes. El doctor terminó con “System is ready” pese a listar GTK/WebKit ausentes; los fallos de build que siguen son evidencia de que no estaban disponibles para esta aplicación.

## Verificaciones

Cada fila tiene un estado único. Los enlaces llevan a los extractos observados de stdout/stderr incluidos aquí; no hay logs externos ni jobs CI.

| Check | Specs | Requerido | Estado | Comando / resultado / salida |
|---|---|---:|---|---|
| C01 | S3, S4 | Sí | passed | Versiones del host; código 0. [Salida](#c01-entorno) |
| C02 | S3, S4 | Sí | passed | `wails3 doctor`; código 0. [Salida](#c02-doctor) |
| C03 | S1 | Sí | passed | `go mod tidy`; código 0. [Salida](#c03-go-mod) |
| C04 | S1, S4 | Sí | passed | `pnpm install --frozen-lockfile --ignore-scripts`; código 0. [Salida](#c04-pnpm-install) |
| C05 | S1 | Sí | passed | `pnpm run build`; código 0. [Salida](#c05-frontend) |
| C06 | S2 | No | passed | `go doc ...WebviewWindowOptions`; API incluye mínimos de ventana. [Salida](#c06-api-ventana) |
| C07 | S3 | Sí | failed | `pkg-config` no resuelve bibliotecas GTK/WebKit requeridas; código 1. [Salida](#c07-dependencias-nativas) |
| C08 | S2, S3 | Sí | failed | `wails3 dev`; código 1 durante `go build`, antes de abrir ventana. [Salida](#c08-dev) |
| C09 | S3 | Sí | failed | `wails3 package`; código 1 durante `go build`, no alcanzó nfpm ni generó RPM. [Salida](#c09-package) |
| C10 | S2 | Sí | not_run | Apertura/cierre, foco y resize manuales; no hubo binario ejecutable por el bloqueo C08. [Motivo](#c10-ventana-manual) |
| C11 | S2, S3 | No | not_run | Verificación Windows/macOS; no hay esas plataformas o CI en este entorno. [Motivo](#c11-otras-plataformas) |
| C12 | S5 | Sí | failed | Exportación PDD automática desde el worktree; código 1 porque su board no contiene el task SQLite. [Salida](#c12-pdd) |
| C13 | S5 | Sí | failed | PoC base dentro del límite; lockfile del PR apilado suma 802 líneas y supera el tope de 600. `.gitignore` excluye artefactos. [Salida](#c13-diff-y-artefactos) |

### C01 — Entorno

- Comando: `uname -sm && go version && node --version && npm --version && wails3 version`
- Resultado: exit code `0`.
- Salida: `Linux x86_64`; `go1.27.5-X:nodwarf5 linux/amd64`; `v26.14.0`; `11.21.3`; `v3.0.0`.

### C02 — Doctor

- Comando: `cd /home/yan2005dris-afk/.pandorx/worktrees/pandorx-u01-wails-poc-a1cd2366/poc-wails-studio-u01/experiments/studio-wails-poc && wails3 doctor`
- Resultado: exit code `0`; Wails `v3.0.0`, Fedora `45`, arquitectura `amd64`, Hyprland/Wayland. El informe del doctor dice `SUCCESS No issues found` y `Your system is ready for Wails development`, pero lista `gcc`, `gtk4` y `webkitgtk-6.0` como no instalados.

### C03 — Go module

- Comando: `cd /home/yan2005dris-afk/.pandorx/worktrees/pandorx-u01-wails-poc-a1cd2366/poc-wails-studio-u01/experiments/studio-wails-poc && go mod tidy`
- Resultado: exit code `0`; resolvió los módulos Go y actualizó `go.mod`/`go.sum` del PoC.

### C04 — Instalación pnpm

- Comando: `cd /home/yan2005dris-afk/.pandorx/worktrees/pandorx-u01-wails-poc-a1cd2366/poc-wails-studio-u01/experiments/studio-wails-poc/frontend && pnpm install --frozen-lockfile --ignore-scripts`
- Resultado: exit code `0` con pnpm `12.26.0`; lockfile vigente, 28 paquetes instalados y sin cambios de resolución.

### C05 — Build frontend

- Comando: `cd /home/yan2005dris-afk/.pandorx/worktrees/pandorx-u01-wails-poc-a1cd2366/poc-wails-studio-u01/experiments/studio-wails-poc/frontend && pnpm run build`
- Resultado: exit code `0`; TypeScript y Vite `8.2.4` terminaron correctamente, con 15 módulos transformados usando pnpm `12.26.0`.
- Salida: `dist/index.html 0.47 kB`; CSS `0.88 kB`; JS `141.79 kB` (gzip `46.25 kB`). `dist/` está excluido por `.gitignore` y no forma parte del PR.

### C06 — API de ventana

- Comando: `cd /home/yan2005dris-afk/.pandorx/worktrees/pandorx-u01-wails-poc-a1cd2366/poc-wails-studio-u01/experiments/studio-wails-poc && go doc github.com/wailsapp/wails/v3/pkg/application.WebviewWindowOptions`
- Resultado: exit code `0`; la API documenta `Width`, `Height`, `MinWidth`, `MinHeight` y `DisableResize`. Esto valida los nombres de API, no el comportamiento visual en ejecución.

### C07 — Dependencias nativas

- Comando: `pkg-config --modversion gtk4 webkitgtk-6.0 glib-2.0 gobject-2.0 gio-unix-2.0 libsoup-3.0`
- Resultado: exit code `1`; `Package ... was not found in the pkg-config search path` para GTK4, WebKitGTK 6.0, GLib, GObject, gio-unix y libsoup.

### C08 — Wails dev

- Comando: `cd /home/yan2005dris-afk/.pandorx/worktrees/pandorx-u01-wails-poc-a1cd2366/poc-wails-studio-u01/experiments/studio-wails-poc && wails3 dev`
- Resultado: exit code `1` en la ejecución inicial con npm; `go build` falló en `pkg-config --cflags ... gtk4 webkitgtk-6.0` antes de abrir la ventana. Tras migrar a pnpm, `pnpm run build` pasó por separado (C05); no se repitió el arranque nativo.

### C09 — Wails package

- Comando: `cd /home/yan2005dris-afk/.pandorx/worktrees/pandorx-u01-wails-poc-a1cd2366/poc-wails-studio-u01/experiments/studio-wails-poc && wails3 package`
- Resultado: exit code `1` en la ejecución inicial con npm; la compilación Go falló con los mismos paquetes pkg-config ausentes. No alcanzó `wails3 tool package`; no se generó RPM. No se repitió el empaquetado tras migrar a pnpm.

### C10 — Ventana manual

- Comando: no ejecutado; prueba manual omitida explícitamente porque C08 no pudo iniciar el shell. Estado `not_run`: no se observó apertura/cierre, foco al entrar/salir, interacción ni resize; no se atribuye éxito a los valores estáticos de configuración `960×600`, mínimos `480×320`.

### C11 — Windows/macOS

- Comando: no ejecutado; no hay Windows/macOS ni job CI disponible. Estado `not_run`; no se afirma compatibilidad ni empaquetado multiplataforma.

### C12 — Exportación PDD

- Comando: `pandorx task export-pdd --slug 'poc-wails-studio-u01' --workspace '/home/yan2005dris-afk/.pandorx/worktrees/pandorx-u01-wails-poc-a1cd2366/poc-wails-studio-u01' --json`
- Resultado: exit code `1`; salida: `board store: get task "poc-wails-studio-u01": PDD task not found`. La consulta inicial `pandorx task show 'poc-wails-studio-u01' --workspace '/tmp/pandorx-u01-wails-poc' --db '/home/yan2005dris-afk/.pandorx/projects/pandorx-u01-wails-poc-a1cd2366/pandorx.db' --json` sí devolvió el plan aprobado; se añadió una nota local sin crear un ticket duplicado ni escribir fuera del worktree. No se sincronizó esta nota con esa base SQLite.

### C13 — Diff y artefactos

- Conteo contra `develop` (`3a5eb45e83af6784081c2d36113e524f8fd8c5f4`): el primer PR contiene 552 líneas, dentro de 600. El segundo PR contiene el lockfile generado (802 líneas), aislado para revisión; por sí solo excede el límite habitual de 600. El stack suma 1.354 líneas.
- Higiene: `git diff --check && git ls-files --others --exclude-standard -z | xargs -0 awk '/[ \t]+$/ { print FILENAME ":" FNR; bad=1 } END { exit bad }'`; exit code `0`, sin errores de whitespace.
- Artefactos: `.gitignore` excluye `.task`, `bin`, `frontend/dist` y `frontend/node_modules`. `pnpm-lock.yaml` está versionado; no se ignora para conservar instalaciones reproducibles. No existe `package-lock.json`.

## Resultado y límites

La plantilla React/TypeScript compila y la API Wails 3.0.0 ofrece los parámetros necesarios para declarar tamaño y mínimos. No se verificaron la ventana nativa, foco, resize ni empaquetado RPM porque Fedora carece de las bibliotecas de desarrollo GTK/WebKit; no se instalaron según la instrucción. La recomendación se limita a continuar la evaluación de Wails como shell tras habilitar esas dependencias y completar la prueba manual. La integración con A24 (#50), Aurora y cualquier decisión de arquitectura definitiva quedan fuera. Sin cierre de issue, PR ni aprobación de revisión; revisión manual pendiente.
