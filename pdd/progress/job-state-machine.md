# Plan: Centralizar y proteger las transiciones de estado del Job

Status: progress

## 1. Descripción y alcance

Implementar la issue #7 sobre la base actual de `develop`. Primero caracterizar las transiciones y sus consumidores; luego definir una política central para los estados existentes y hacer que las mutaciones de SQLite la apliquen con compare-and-set. Preservar fencing de lease, recuperación, revisión humana y operaciones administrativas ya aprobadas.

No añadir estados (`retry_wait`, `cancelling`, `cancelled`), no cambiar permisos ni incorporar un bus de eventos nuevo. Si el inventario descubre que completar una transición requiere cambios de contrato o persistencia de eventos no cubiertos, detener esa parte y proponer un plan específico antes de ampliar alcance.

Tamaño estimado: M (250–500 líneas; reestimar tras auditoría). Una sola PR a `develop`, máximo 600 líneas de diff contra la base inmediata. Si excede el límite, dividir en PRs apilados con cortes verificables.
Estrategia de entrega: Single Pull Request a `develop`.

## 2. Dependencias previas

- Issue #2 cerrada tras integrar fencing, guards de expiración y pruebas de concurrencia.
- Base verificada: `origin/develop` en `d2f93ee407d68c5088826890fb4beee3b2864353`.
- Componentes a reutilizar: `DelegateJobState`, predicados SQL actuales, `ErrLeaseLost`, `VerifyLease`, transiciones de pausa/reanudación y eventos existentes.
- Modo elegido por el usuario: delegación Pandorx con implementer; revisión automática no autorizada. Confirmar política y perfil efectivo antes de delegar.

## 3. Specs numeradas

- **S1 — Inventario fiel:** enumerar estados y toda operación/caller que escribe estado; registrar estado de origen/destino, actor, lease requerido, autorización, terminalidad y evento/evidencia. Identificar rutas indirectas de revisión y recuperación.
- **S2 — Modelo central:** definir una función/tabla pura de transiciones para los estados existentes. Rechazar transiciones inválidas y terminales protegidos con error estable. Las excepciones administrativas deben ser explícitas y nombradas; no inferir autorización desde el estado solamente.
- **S3 — Persistencia CAS:** las operaciones de SQLite aplican estado de origen/destino esperado en el `UPDATE`; las mutaciones operativas conservan owner, `lease_generation` y vigencia. Una carrera tiene un solo ganador y no modifica campos ante rechazo.
- **S4 — Compatibilidad:** mantener el comportamiento observado de claim/recovery, Complete/Fail/Skip, checkpoint humano, `ResumeWithAnswer`, `ResolveSuspendedJob`, `Expire` y `ExpireClaimed`. No modificar formato persistido ni crear migración sin necesidad probada.
- **S5 — Auditoría de transición:** reutilizar el registro durable/eventos existentes donde aplique; documentar con precisión las transiciones que no emiten evento y por qué. No afirmar cobertura durable completa ni crear almacenamiento paralelo.
- **S6 — Verificación:** pruebas de tabla de transición, cada mutación crítica, terminales, flujos humanos, dos conexiones SQLite independientes y ejecución `-race`; ejecutar paquetes afectados, `go vet` y gates CI disponibles.

## 4. Contrato de entrada

- Entradas: estado persistido, comando de transición, identidad del worker/lease cuando aplique y datos de la operación.
- El modelo de dominio valida la combinación estado actual → destino y la clase de actor; el repositorio hace la mutación atómica con el mismo estado esperado y fencing vigente para escrituras operativas.
- Los caminos administrativos explícitos usan guardas CAS sobre estados suspendidos o queued; no pueden escribir sobre un job en ejecución ni terminal.
- No cambiar las APIs públicas salvo que la auditoría demuestre una laguna imposible de cerrar internamente; en tal caso, presentar el cambio de contrato antes de implementarlo.

## 5. Contrato de salida

- Transición permitida: exactamente una modificación coherente de estado y campos asociados.
- Transición inválida, estado obsoleto o lease perdido: error estable, cero filas modificadas y ningún efecto secundario/evento terminal atribuible a la transición rechazada.
- Dos operaciones concurrentes incompatibles: una gana y la otra recibe conflicto; no se sobrescriben resultados ni se rompen pausas humanas.
- La matriz documenta qué transiciones dejan evento durable y cuáles quedan pendientes de trabajo separado.

## 6. Seguridad y resiliencia

- Probar con SQLite temporal; usar dos conexiones independientes y barreras deterministas para las carreras.
- **Plan de pruebas destructivas:** toda prueba de concurrencia, estado terminal, lock contention o rollback usa DB/repositorio efímero bajo `t.TempDir`; inyectar fallos y comprobar que el estado previo y los datos sobreviven a la transición rechazada. No apuntar a la base real ni a worktrees del usuario.
- No modificar jobs, bases o worktrees reales. No llamar proveedores externos.
- Preservar owner, fencing, idempotencia y estados terminales. No introducir fallback silencioso ni reintentos.
- Evitar una lectura previa como sustituto de CAS: la condición debe residir en la mutación SQL.
- Revisar que las respuestas humanas y la recuperación de leases no queden atrapadas por una regla genérica incorrecta.

## 7. Archivos afectados

- `internal/project/domain/delegate_job.go`: modelo/errores puros de transición si la auditoría confirma que deben vivir allí.
- `internal/project/adapters/sqlite/delegate_job_repository_sqlite.go` y pruebas relacionadas: CAS y cobertura de estados.
- `internal/project/app/delegate_jobs/`: contrato de errores o coordinación, solo si es necesario.
- Adaptador de eventos solo si el registro existente puede cubrir la transición sin crear otro mecanismo.
- `pdd/progress/job-state-machine.md`: inventario, decisiones, comandos y resultados observados.

## 8. Evidencia

Pendiente de aprobación e implementación. Registrar primero la matriz observada; incluir pruebas rojas previas para transiciones inválidas y carreras. Registrar comandos completos, resultado por plataforma, tamaño de diff y cualquier desviación del contrato.

## 9. Revisión y memoria

Esperar aprobación humana de este plan antes de editar código. Delegación autorizada por el usuario; antes de iniciarla verificar `pandorx delegation status` y perfil efectivo. Mantener revisión automática desactivada hasta autorización independiente. En revisión manual, comprobar cada caller y criterio de #7, comprobar diff ≤600 líneas y no cerrar issues siguientes automáticamente. Memoria de proyecto no disponible en el primer intento por base SQLite inexistente; reintentar cuando el entorno lo permita y registrar la decisión con referencia verificable.
