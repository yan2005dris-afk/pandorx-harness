# Plan: [A11] Evaluar límites entre varios workers y contención

Status: progress

## 1. Descripción y alcance
[A11] Evaluar límites entre varios workers y contención

Tamaño estimado: S (~10-50 líneas).
Estrategia de entrega: Single Pull Request a `develop`, con caracterización y evidencia; sin cambios de producción.

## 2. Dependencias previas
- A10 #36 merged in PRs #101 and #102
- A09 #35 merged in PR #100

## 3. Specs numeradas
- **S1**: S1: Ensayo con dos procesos — Añadir una prueba de integración que ejecute dos procesos worker de prueba independientes, cada uno con Pool concurrency=2, y que reclamen jobs de una misma SQLite temporal. Usar la API de Pool y el repositorio existentes; no crear un límite global ni cambiar producción.
- **S2**: S2: Medir concurrencia y contención — Sincronizar el inicio de runners fake para observar concurrencia agregada; verificar el límite local de cada proceso, claims únicos y finalización del ensayo. Registrar latencia de Claim por proceso y máximo observado, sin imponer umbrales temporales frágiles.
- **S3**: S3: Decisión y límites — Actualizar el PDD con los resultados y decidir, con el contrato actual y la ausencia/presencia de un presupuesto agregado explícito, si se justifica un límite compartido. Separar evidencia de la recomendación; cualquier mecanismo global queda fuera de este trabajo.

## 4. Contrato de entrada
Workerpool A10, repositorio SQLite actual, dos procesos de prueba, base de datos y archivos de resultado temporales, runner fake sincronizado por loopback.

## 5. Contrato de salida
Prueba determinista del comportamiento de dos procesos y métricas de concurrencia/espera de Claim; decisión fundamentada sobre necesidad de un límite global, registrada en el PDD. Sin cambios de producción, esquema, contratos o política.

## 6. Seguridad y resiliencia
El ensayo no usa proveedores reales ni datos reales. Procesos hijos acotados por timeout y limpieza; coordinación de prueba solo en loopback.
- Destructive Testing Plan:
  Crear DB y archivos auxiliares bajo t.TempDir(); iniciar procesos con exec.CommandContext y un listener 127.0.0.1:0; cerrarlos/cancelarlos en cleanup incluso si falla una aserción; no tocar DB del usuario.

## 7. Archivos afectados
- `internal/orchestration/app/workerpool/multiprocess_test.go`
- `pdd/progress/evaluate-multiprocess-admission-a11.md`
- `pdd/tasks/evaluate-multiprocess-admission-a11.md`

## 8. Evidencia y decisión
S1/S2: Dos procesos OS compartieron SQLite temporal y la barrera loopback; concurrency=2 por pool produjo máximo agregado 4/local 2, 8 claims únicos, filas running/gen1 y dueño por proceso. Ambos salieron; Claim midió llamadas con y sin jobs, sin umbrales. S3: el contrato no define presupuesto agregado; JOB-08/JOB-10 son propuestas, no requisito aprobado. No se justifica cap global; reconsiderar con presupuesto y ámbito/propietario definidos.
| Specs | Required | State | Exact command/job | Exit/result and observed output | Output link |
|---|---:|---|---|---|---|
| S1/S2 | yes | passed | `go test ./internal/orchestration/app/workerpool -run '^TestMultiprocessAdmissionAcrossProcesses$' -count=1 -v` | 0; `process-a` 15 claims/13.461062ms total/5.026906ms max, `process-b` 11/12.15268ms/3.973975ms; aggregate max 4, local max 2 each, 8 unique jobs, both processes exited; PASS/package 0.282s. | Inline; no separate log artifact. |
| S1/S2 | yes | passed | `go test ./internal/orchestration/app/workerpool -count=1 -v` | 0; all workerpool tests PASS/package 0.734s; multiprocess aggregate max 4/local max 2 each, 8 unique jobs, both processes exited. | Inline; no separate log artifact. |
| S1/S2 | yes | passed | `go test -race ./internal/orchestration/app/workerpool -run '^TestMultiprocessAdmissionAcrossProcesses$' -count=1 -v` | 0; `process-a` 11 claims/117.740328ms total/37.410792ms max, `process-b` 11/128.102582ms/31.90174ms; aggregate max 4, local max 2 each, 8 unique jobs, both processes exited; PASS/package 2.506s, no race reported. | Inline; no separate log artifact. |
| S1/S2 | yes | passed | `gofmt -w internal/orchestration/app/workerpool/multiprocess_test.go && gofmt -d internal/orchestration/app/workerpool/multiprocess_test.go` | 0; no output/diff. | Inline; no separate log artifact. |
| S1/S2/S3 | yes | passed | `git diff --check develop` | 0; no output/errors. | Inline; no separate log artifact. |
| S1/S2/S3 | yes | passed | `git diff --numstat develop | awk '{added += $1; deleted += $2} END {total=added+deleted; print "added=" added, "deleted=" deleted, "total=" total, "max=400"; if (total > 400) exit 1}'` | 0; `added=400 deleted=0 total=400 max=400`, cumple el presupuesto por 0 líneas. | Inline; no separate log artifact. |
| S1/S2/S3 | no | not_run | CI job: none | No CI job started from this worktree; local required checks were run. | No link available. |
