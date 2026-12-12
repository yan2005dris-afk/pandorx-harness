# Progreso PDD: PoC multiplataforma de Wails para Studio (U01)

Status: progress

El plan aprobado completo permanece en el task SQLite `poc-wails-studio-u01`. Este registro complementa S1–S5 con evidencia del worktree; el informe detallado está en [`docs/experiments/studio-wails-poc.md`](../../docs/experiments/studio-wails-poc.md).

## 8. Ejecución y evidencia

- Entorno observado: Fedora Linux 45 Workstation, amd64, Hyprland/Wayland; Wails `v3.0.0`, Go `1.27.5-X:nodwarf5`, Node `v26.14.0`, pnpm `12.26.0`.
- S1: `go mod tidy`, `pnpm install --frozen-lockfile --ignore-scripts` y `pnpm run build` terminaron con código 0; TypeScript y 15 módulos Vite compilaron. Versiones directas y licencias en el informe.
- S2: `go doc ...WebviewWindowOptions` confirma `MinWidth`/`MinHeight`; prueba visual de apertura/cierre, foco y resize queda `not_run` porque no se pudo compilar el binario.
- S3: `wails3 doctor` terminó 0 y enumeró GTK4/WebKitGTK 6.0 ausentes. `wails3 dev` y `wails3 package` fallaron en `pkg-config`/`go build` con código 1; no hubo ventana ni RPM.
- S4: conclusión limitada a continuar la evaluación tras habilitar dependencias Linux y completar la inspección manual. Windows/macOS no verificados.
- S5: el PoC se mantiene aislado en `experiments/studio-wails-poc/`; sin IPC, servicios, sockets, eventos, mocks de tareas, Aurora ni A24. Ver conteo final y limpieza en C13 del informe.
- La implementación se publicará en dos PRs apilados: el primero contiene el PoC y la configuración pnpm; el segundo añade `pnpm-lock.yaml` y activa la instalación congelada. El lockfile generado supera por sí solo el umbral habitual de 600 líneas; se mantiene versionado para que la instalación sea reproducible.
- La exportación `pandorx task export-pdd` desde este worktree falló porque su board local no contiene el task SQLite. Se consultó el plan con el `--db` indicado y no se creó un duplicado; esta nota no se importó a la base SQLite del workspace principal.
