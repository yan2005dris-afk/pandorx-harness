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

## 8. Evidencia y decisión
S1/S2: Dos procesos OS compartieron SQLite temporal y la barrera loopback; concurrency=2 por pool produjo máximo agregado 4/local 2, 8 claims únicos, filas running/gen1 y dueño por proceso. Ambos salieron; Claim midió llamadas con y sin jobs, sin umbrales. S3: el contrato no define presupuesto agregado; JOB-08/JOB-10 son propuestas, no requisito aprobado. No se justifica cap global; reconsiderar con presupuesto y ámbito/propietario definidos.
| Specs | Required | State | Exact command/job | Exit/result and observed output | Output link |
|---|---:|---|---|---|---|
| S1/S2 | yes | passed | `go test ./internal/orchestration/app/workerpool -run '^TestMultiprocessAdmissionAcrossProcesses$' -count=1 -v` | 0; `process=process-a claim_calls=11 claim_total=12.153101ms claim_max=3.891029ms`; `process=process-b claim_calls=15 claim_total=11.116892ms claim_max=2.428048ms`; `aggregate_runner_max=4 per_process_runner_max=map[process-a:2 process-b:2] unique_jobs=8 max_claim_observed=3.891029ms both_processes_exited=true`; PASS/package 0.279s. | Inline; no separate log artifact. |
| S1/S2 | yes | passed | `go test ./internal/orchestration/app/workerpool -count=1 -v` | 0; `process=process-a claim_calls=15 claim_total=11.508598ms claim_max=3.967002ms`; `process=process-b claim_calls=11 claim_total=14.53447ms claim_max=4.414955ms`; `aggregate_runner_max=4 per_process_runner_max=map[process-a:2 process-b:2] unique_jobs=8 max_claim_observed=4.414955ms both_processes_exited=true`; package PASS 0.765s. | Inline; no separate log artifact. |
| S1/S2 | yes | passed | `go test -race ./internal/orchestration/app/workerpool -run '^TestMultiprocessAdmissionAcrossProcesses$' -count=1 -v` | 0; `process=process-a claim_calls=8 claim_total=152.701152ms claim_max=53.574888ms`; `process=process-b claim_calls=12 claim_total=146.835326ms claim_max=51.670115ms`; `aggregate_runner_max=4 per_process_runner_max=map[process-a:2 process-b:2] unique_jobs=8 max_claim_observed=53.574888ms both_processes_exited=true`; package PASS 2.509s. | Inline; no separate log artifact. |
| S1/S2 | yes | passed | `gofmt -d internal/orchestration/app/workerpool/multiprocess_test.go` | 0; no output/diff. | Inline; no separate log artifact. |
| S1/S2/S3 | yes | passed | `git diff --check` | 0; no output/errors. | Inline; no separate log artifact. |
| S1/S2/S3 | yes | passed | `git diff --numstat develop && wc -l internal/orchestration/app/workerpool/multiprocess_test.go` | 0; `45 0 pdd/progress/evaluate-multiprocess-admission-a11.md`, `26 0 pdd/tasks/evaluate-multiprocess-admission-a11.md`, `320 internal/orchestration/app/workerpool/multiprocess_test.go`; total 391, 9 under maximum 400 and 11 over objective 380. | Inline; no separate log artifact. |
| S1/S2/S3 | no | not_run | CI job: none | No CI job started from this worktree; local required checks were run. | No link available. |
