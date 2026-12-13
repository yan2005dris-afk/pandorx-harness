# Plan: Eximir el lockfile de pnpm del límite de tamaño del PR

Status: review

## 1. Descripción y alcance

El gate de tamaño del PR debe conservar el límite de 600 líneas para cambios de código y documentación, pero hoy cuenta también las 802 líneas del lockfile generado por pnpm 12.26.0. El segundo PR para U01 suma 805 líneas en total y no puede pasar el gate actual, aunque el lockfile sea el único archivo grande.

Implementar una excepción explícita para el archivo `pnpm-lock.yaml`: excluir sus inserciones y eliminaciones del numerador del límite, informar esos conteos en la salida de `pandorx pdd pr-size` y mantener el límite estricto de 600 para todos los demás archivos del diff.

La excepción es deliberadamente estrecha. No se ignorará el lockfile en Git, no se cambiará el límite, no se eximirán otros lockfiles ni archivos YAML, y no se modificará el workflow de CI. La prueba del PoC U01 sigue separada en sus dos PRs aprobados; este work item habilita la validación del segundo PR con el gate del repositorio.

Tamaño estimado: S (~50–150 líneas de código y pruebas).
Estrategia de entrega: un PR a `develop`, máximo 600 líneas contabilizadas por el gate.

## 2. Dependencias previas

- Ninguna dependencia de código.
- Contexto motivador: PR local `feat/poc-wails-studio-u01-lockfile`, basado en `feat/poc-wails-studio-u01`; contiene 802 líneas de lockfile y 3 líneas añadidas/1 eliminada del Taskfile.
- El usuario autorizó preparar este PDD después de acordar conservar y versionar el lockfile.

## 3. Specs numeradas

- **S1 — Allowlist exacta:** `MeasurePRDiff` clasifica como excluidas solo las rutas cuyo nombre final es exactamente `pnpm-lock.yaml`. La ruta cuenta como una excepción a la vez, incluyendo alta, modificación o eliminación. Otros nombres, extensiones y paths siguen dentro del presupuesto.
- **S2 — Límite de cambios revisables:** `PRDiff.CheckLimit` aplica 600 a la suma de adiciones y eliminaciones de archivos no exentos. Si esa suma excede 600, el comando falla aun cuando el PR también cambie el lockfile.
- **S3 — Salida auditable:** la salida existente del comando preserva base, head, merge-base y límite, y agrega una línea con path y adiciones/eliminaciones de cada lockfile excluido. Un cambio de lockfile nunca queda oculto en el resumen.
- **S4 — Regresión:** pruebas de repositorio Git temporal verifican (a) un lockfile mayor de 600 más cambios menores de código pasa y muestra ambos conteos; (b) código no exento mayor de 600 falla; (c) código mayor de 600 más lockfile grande también falla; (d) un `package-lock.json` mayor de 600 falla.
- **S5 — Uso real:** ejecutar `pandorx pdd pr-size --base develop --head <rama-lockfile>` en el stack U01 y comprobar que contabiliza únicamente el cambio no exento y lista el lockfile con su tamaño.

## 4. Contrato de entrada

Refs Git válidos `base` y `head`. `MeasurePRDiff` calcula la merge-base y el diff textual usando `git diff --numstat -z`. Los paths se comparan con el basename exacto `pnpm-lock.yaml`; paths NUL-delimited y renames deben seguir parseándose correctamente.

## 5. Contrato de salida

El resultado distingue:

- cambios contabilizados (todos los paths menos `pnpm-lock.yaml`): total comparado con el máximo de 600;
- lockfiles excluidos: lista de path y conteo añadido/eliminado.

El proceso retorna error si el total contabilizado supera 600. Los archivos binarios siguen reportándose como revisión aparte y no añaden líneas, conforme al comportamiento existente.

## 6. Seguridad y resiliencia

La excepción no debe convertirse en un bypass de cambios de código bajo nombre arbitrario: allowlist exacta de `pnpm-lock.yaml`, sin glob ni extensión genérica. Las pruebas usan repositorios efímeros bajo `t.TempDir()` y commits locales. El lockfile permanece versionado; CI puede seguir validándolo con `pnpm install --frozen-lockfile`.

No se añade parser YAML ni se valida semánticamente el lockfile en este comando; el gate mide tamaño, no integridad de dependencias. La validación de consistencia corresponde a pnpm frozen install.

## 7. Archivos afectados

- `internal/orchestration/domain/pr_diff.go`
- `internal/orchestration/domain/pr_diff_test.go` (o el test focalizado existente)
- `cmd/pandorx/pr_size_cmd.go` si hace falta para presentar los contadores
- `pdd/progress/pr-size-lockfile-exception.md`

Sin cambios a `.github/workflows/pr-size.yml`, `go.mod`, dependencias ni configuración de CI.

## 8. Evidencia y garantías observadas

### Caracterización existente

- `.github/workflows/pr-size.yml` ejecuta `pandorx pdd pr-size` y nombra el gate `PR diff at most 600 lines`.
- `internal/orchestration/domain/pr_diff.go` define `MaxPRDiffLines = 600`; actualmente `MeasurePRDiff` suma todos los archivos textuales y `CheckLimit` rechaza el total.
- El commit local del PoC U01 contiene 552 líneas y el commit de lockfile añade 804 inserciones y 1 eliminación: el segundo PR suma 805 y falla el comportamiento actual.
- pnpm 12.26.0 genera un lockfile de 802 líneas para este PoC. La instalación congelada y el build frontend pasan; el lockfile se mantiene versionado para reproducibilidad.

### S1–S3: clasificación y salida auditable

- `PRDiff` conserva `Additions`/`Deletions` solo para archivos contados por el gate, y añade `ExcludedFiles` con path y cantidades para el lockfile permitido.
- `excludedFromPRDiffLimit` exceptúa únicamente basenames `pnpm-lock.yaml`; `package-lock.json` y otros archivos siguen contándose. La salida CLI lista cada lockfile excluido y sus inserciones/eliminaciones.
- La salida del caso real U01 es: `+2 -1, 3/600 counted lines` para el Taskfile, seguida de `Excluded generated lockfile "experiments/studio-wails-poc/frontend/pnpm-lock.yaml": +802 -0 lines`.

### S4–S5: regresión y caso real

- C1 — `gofmt -w internal/orchestration/domain/pr_diff.go internal/orchestration/domain/pr_diff_test.go cmd/pandorx/pr_size_cmd.go && go test ./internal/orchestration/domain -run 'TestMeasurePRDiffExcludesPnpmLockfileFromLimit|TestPRDiffAgainstStackBase|TestCheckPRDiffLimit' -count=1`; exit `0`, `ok .../internal/orchestration/domain 0.275s`.
- C2 — `go test ./internal/orchestration/domain -count=1`; primer intento tras refactorizar la tabla falló porque faltaba `rejects: true` en el caso combinado. Se corrigió solo la expectativa del test; repetición exit `0`, `ok .../internal/orchestration/domain 0.290s`.
- C3 — `go run ./cmd/pandorx pdd pr-size --base 8f6f5f77f8d968dd459cdc07cf5619f085dca056 --head 334658ba794ad5a6f65112a5ff617823d090e94e`; exit `0`. El diff de código/Taskfile queda en `3/600`; el lockfile excluido se informa como `+802 -0`.
- C4 — Las pruebas de dominio cubren lockfile pnpm grande permitido, cambio normal de 601 líneas rechazado, código sobre el límite junto con lockfile grande rechazado y `package-lock.json` grande contado.
- C5 — `go vet ./internal/orchestration/domain ./cmd/pandorx && git diff --check`; exit `0`, sin observaciones.
- C6 — `go run ./cmd/pandorx pdd pr-size --base develop --head 8f6f5f77f8d968dd459cdc07cf5619f085dca056`; exit `0`, primer PR de U01: `552/600 counted lines`; aviso existente sobre recomendación de 400.
- La instalación congelada y el build frontend de U01 pasaron con pnpm `12.26.0` mediante `wails3 task common:build:frontend`; esta comprobación se ejecutó en el worktree de U01.
- CI remoto no ejecutado. Revisión manual sin hallazgos: la exclusión solo coincide con `pnpm-lock.yaml`, los contadores excluidos se imprimen en CLI y los archivos restantes siguen pasando por el límite existente.

## 9. Memoria y fuentes

- `pandorx memory search "PR size gate generated lockfiles 600 lines"`: no se encontró una decisión específica sobre excepciones de lockfiles; hay historial de PDD con el mismo límite estricto.
- Código fuente local inspeccionado: `.github/workflows/pr-size.yml`, `cmd/pandorx/pr_size_cmd.go` e `internal/orchestration/domain/pr_diff.go`.
- Documentación oficial de pnpm consultada: [formato del lockfile](https://pnpm.io/13.x/lockfile) y [pnpm install](https://pnpm.io/13.x/cli/install), para confirmar el rol del lockfile fijado a pnpm 12 y la instalación congelada de CI.
- El cierre todavía queda pendiente de PR/commit mergeado; no se escribió memoria de proyecto.

## Decisiones requeridas

- El usuario aprobó esta excepción exacta y eligió ejecución directa en el Orquestador el 2026-12-12.

## Revisión manual

Veredicto: aprobado sin hallazgos bloqueantes.

- `internal/orchestration/domain/pr_diff.go:55` aplica la allowlist exacta del basename `pnpm-lock.yaml`; `CheckLimit` sigue operando sobre las líneas contadas de todos los demás archivos.
- `cmd/pandorx/pr_size_cmd.go:22` imprime el total sujeto al límite y lista cada lockfile excluido con inserciones/eliminaciones, haciendo visible el volumen revisable.
- `internal/orchestration/domain/pr_diff_test.go:90` cubre lockfile grande permitido, código sobre el límite, combinación de ambos y `package-lock.json` aún contado.
- La excepción identifica el archivo por nombre y no parsea su contenido YAML; la salida muestra sus líneas y el criterio aprobado limita el bypass al lockfile de pnpm.
- Verificaciones observadas: suite de domain pasa, `go vet` focalizado pasa, el comando real sobre el PR de U01 devuelve `3/600 counted lines` y reporta `+802 -0` aparte; `git diff --check` pasa.
- CI remoto no se ejecutó. El resultado se limita a la evidencia local registrada en sección 8.
