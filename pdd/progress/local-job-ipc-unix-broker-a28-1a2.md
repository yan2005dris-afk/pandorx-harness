# Plan: A28.1a.2 — Broker opt-in A25 sobre socket Unix

Status: progress

## 1. Descripción y alcance
A28.1a.2 — Broker opt-in A25 sobre socket Unix

Tamaño estimado: M (~100-400 líneas).
Base: una rama nueva desde `develop`, que ya contiene el PR #131 (merge commit `a8494cad01aafb407633d8ca160d8387e09e9e6e`) y el PR #132. No es un PR apilado. Medir contra la base inmediata (objetivo ≤400 líneas; máximo 600). El cliente persistente A28.1b depende de este PR.

## 2. Dependencias previas
- A28.1a.1 / PR #131 mergeado a `develop`; el listener autenticado por UID está en `cmd/pandorx/job_unix_endpoint.go`.
- A24 (#50), A25 (#51) y A27 (#53) cerradas.
- PR #132 mergeado; corrigió la URI SQLite read-only de Windows, que no forma parte de este alcance.

## 3. Specs numeradas
- **S1**: Broker explícito con despacho A25 — Añadir comando/servicio opt-in que atienda conexiones mediante el listener A28.1a.1 y reutilice el dispatcher A25. No iniciar daemon automático ni modificar STDIO, métodos, IDs, eventos, cursores o efectos de jobs/answer. Mantener workspace/DB fijo.
- **S2**: Límites y aislamiento — Limitar conexiones, frames y buffers con valores finitos. Un cliente lento no bloquea el accept loop ni otros clientes ni causa crecimiento sin límite; se cierra esa conexión. EOF/cierre no muta ni cancela Jobs. Mantener el cursor exclusivo A25 para que el cliente futuro pueda reanudar sin adelantar eventos.
- **S3**: Pruebas nativas de integración Linux/macOS — Probar el protocolo A25 a través del broker: conexión autorizada, orden/cursor del feed, EOF no mutante, frame sobredimensionado, límite de conexiones, cliente lento aislado y compatibilidad STDIO. La CI ya tiene runners Linux y macOS, pero su filtro actual solo ejecuta los tests STDIO; ampliar el comando `job-stdio` para incluir `TestJobUnixBroker`, `TestJobUnixEndpoint` y `TestListenJobUnixEndpoint` en ambos runners. No afirmar verificación nativa de macOS si su job no ejecuta esos tests.

## 4. Contrato de entrada
Interfaz segura del listener A28.1a.1 (`job_unix_endpoint.go`) y dispatcher/framing A25. No cambiar contratos versionados ni el schema SQLite.

## 5. Contrato de salida
Broker Unix local opt-in que atiende A25 con límites de recursos y permite múltiples conexiones aisladas. Se convierte en la base de A28.1b (cliente/cursor durable); named pipes Windows queda para A28.2.

## 6. Seguridad y resiliencia
No abrir endpoint si falla identidad/permisos; aplicar límites finitos; cierre y EOF no cambian estado del Job; identidad limitada a cuenta OS.
- Destructive Testing Plan:
  Usar DB/Jobs sintéticos, socket temporal y procesos de prueba bajo t.TempDir. No conectar ni modificar recursos reales.

## 7. Archivos afectados
- `cmd/pandorx/job_cmd.go`
- `cmd/pandorx/job_stdio.go`
- `cmd/pandorx/job_unix_broker.go`
- `cmd/pandorx/job_unix_broker_test.go`
- `cmd/pandorx/job_unix_unsupported.go`
- `.github/workflows/ci.yml` (ampliar el filtro de pruebas en los jobs nativos Linux/macOS; no añadir runner nuevo)
- `docs/architecture/job-subscription-local-ipc-v1.md`
- `pdd/progress/local-job-ipc-unix-broker-a28-1a2.md`
