# Task: Scheduling multiproveedor con límites y prioridades (JOB-10)

Slug: multiprovider-job-scheduling-j10
Status: active
Date: 2026-12-16

## Context

Scheduling multiproveedor con límites y prioridades (JOB-10, #11). Plan aprobado en `pdd/progress/multiprovider-job-scheduling-j10.md`. Construye sobre el scheduling durable de reintentos de JOB-08 (#157-#159); no lo duplica. WU7 (presupuestos de tokens) queda diferido a #13.

## Specs

S1. Límites entre procesos: concurrencia global y por proveedor/modelo aplicada sobre todos los workers de la base; un proveedor saturado no bloquea a otros (claim salta scopes sin capacidad).
S2. Prioridad y anti-inanición: prioridad explícita por Job, mayor primero, desempate determinista y promoción tras `starvationWait` de 15 min con dos niveles; regla pura y testeable con reloj inyectado.
S3. Retry-After y rate limits: señal tipada del adaptador (no string matching en el scheduler); siguiente intento respeta `Retry-After` con cap 15 min y jitter 30 s; cooldown compartido de proveedor; nunca se reintenta un fallo ambiguo o posterior a efecto.
S4. Admisión por recursos: se conserva el gate local de memoria; la capacidad durable de S1 es la nueva dimensión; se documenta lo local/heurístico.
S5. Fallback explícito y auditable: desactivable por defecto, solo candidatos declarados y validando capacidades, permisos, modelo solicitado, herramientas, restricciones, presupuesto y gobernanza; decisión registrada y sin sustitución silenciosa.
S6. Capacidades requeridas: se validan contra el adaptador resuelto antes de encolar y de ejecutar; sin fallback, error con código claro.
S7. Configuración efectiva registrada: política resuelta persistida en log durable; límites globales desde configuración compartida, sin flags divergentes por proceso.
S8. Compatibilidad y entrega: comportamiento actual intacto por defecto; migraciones aditivas; APIs/CLI conservadas; cada PR ≤600 líneas contra su base; pruebas con recursos temporales.

## Tasks

- [x] T1: WU1 - prioridad durable y orden de claim (schema v10).
- [x] T2: WU2 - política de scheduling y configuración efectiva (v11).
- [x] T3: WU3 - capacidad global y por proveedor/modelo en el claim.
- [x] T4: WU4 - promoción anti-inanición.
- [x] T5: WU5 - `Retry-After` y cooldown de proveedor (v14; v12 era el plan original, v13 lo ocupó la revisión de tareas de A34.2).
- [x] T6: WU6 - fallback explícito y capacidades requeridas (v15).
- [ ] T7: Verificar con pruebas multiproceso, SQLite temporal y `-race`; medir cada PR contra su base.

## Log

- L1: Task creado desde el plan aprobado el 2026-12-16.
- L2: 2026-12-16 T1/WU1 completada: prioridad durable por Job ([-100,100], default 0), claim `ORDER BY priority DESC, seq ASC`, esquema workspace v10 aditivo sin backfill, `--priority` solo con `--background`, fingerprint de request v3 y pruebas de orden, empate, rango y migración v9→v10. Verificado con `go build ./...` y `go test -race` en los paquetes tocados (diff ≤600 líneas).
- L3: 2026-12-17 T2/WU2 completada: sección `scheduling` compartida con resolución workspace > máquina > default y validación estricta de límites y duraciones; política efectiva registrada en el log durable del worker (hash sha256 estable + valores JSON) y `--concurrency` acotado por el límite global compartido. Esquema workspace v11 con índice de capacidad por proveedor/modelo; según D10 no hay tabla dedicada ni subcomando. Verificado con `go build ./...`, `go vet` y `go test -race` en los paquetes tocados (diff ≤600 líneas).
- L4: 2026-12-17 T3/WU3 completada: `ClaimScheduled` opcional aplica los límites global, por proveedor y por proveedor/modelo sobre todos los workers de la base, con conteo y CAS en una transacción `BEGIN IMMEDIATE` corta sobre el índice `(state, provider, model)`; un scope saturado solo se excluye a sí mismo y se devuelve `ErrCapacitySaturated` cuando hay trabajo pero no capacidad. Límites "por proyecto" = por base de datos; el gate local de memoria se conserva. Sin subida de esquema (v12). Verificado con `go build ./...`, `go vet` y `go test -race` en los paquetes tocados (diff ≤600 líneas).
- L5: 2026-12-17 T4/WU4 completada: promoción anti-inanición de dos niveles con `priority_aging_wait` (15m por defecto) desde la política compartida de WU2; la regla pura `SchedulingPolicy.StarvationCutoff/Promoted` recibe el reloj inyectado y el claim ordena `CASE WHEN COALESCE(queued_at, created_at) <= cutoff THEN 0 ELSE 1 END, priority DESC, queue time ASC, seq ASC` sobre el orden y la capacidad de WU1/WU3. Un umbral 0 o negativo desactiva la promoción y conserva el orden previo; una política solo de aging también entra por `ClaimScheduled`. Sin subida de esquema (v12). Verificado con `go build ./...`, `go vet` y `go test -race` en los paquetes tocados (diff ≤600 líneas).
- L6: 2026-12-17 T5/WU5 completada: señal tipada `ProviderRateLimit` construida por el adaptador (HTTP 429 + `Retry-After` parseado ahí, sin string matching en el scheduler), reintento con espera `max(backoff, Retry-After)` acotada a 15m y jitter aditivo de 30s (el recorte se registra como `capped` en el detalle del evento), cooldown de proveedor durable compartido que no bloquea a otros proveedores y un rate limit post-efecto que solo deja cooldown sin reejecutar el Job. Esquema workspace v14 aditivo (detalle de eventos y tabla de cooldowns). Verificado con `go build ./...`, `go vet` y `go test -race` en los paquetes tocados (diff ≤600 líneas).
- L7: 2026-12-17 T6/WU6 completada: fallback de step opt-in (`fallback_mode: explicit`, default off) con cadenas declaradas por rol o proveedor validadas contra adaptadores disponibles, capacidades requeridas, modelo estricto salvo `allow_model_override` y auditoría en el StepRecord (`fallback_decisions`); `required_capabilities` durable en el Job (esquema workspace v15) y en el request hash v4, validada al encolar y al ejecutar, con `provider_capability_unavailable` sin sustitución. Verificado con `go build ./...`, `go vet` y `go test -race` en los paquetes tocados (diff ≤600 líneas).
