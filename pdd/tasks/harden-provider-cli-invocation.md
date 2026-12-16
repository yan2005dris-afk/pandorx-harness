# Task: Endurecer invocaciones CLI de proveedores

Slug: harden-provider-cli-invocation
Status: active
Date: 2026-12-16

## Context

Endurecer invocaciones CLI de proveedores

## Specs

S1. Workspace correcto: Claude y mcode ejecutan el proceso desde ProviderRequest.WorkspaceDir; el comportamiento de Codex, Junie y antigravity se conserva.
S2. Prompt fuera de argv cuando el CLI lo soporta: Claude y Codex reciben el prompt por stdin tanto en sesiones nuevas como al reanudar; se conserva el contrato JSON y prompts que empiezan con guion.
S3. Credencial Junie fuera de argv: No pasar JUNIE_API_KEY en --auth. Pasar la credencial por entorno y preservar la precedencia del valor APIKey explícito respecto a ExtraEnv; no afirmar aislamiento frente a procesos del mismo usuario.
S4. Contratos protegidos por pruebas: Añadir o ajustar pruebas que inspeccionen argv, stdin, cwd y entorno para las cuatro adaptaciones; no alterar aider, OpenCode, políticas de aprobación, ni el formato de tarea de Junie.
S5. Límites de verificación reportados con precisión: Correr suites afectadas, go test ./..., go vet ./..., formato y diff-check; distinguir ejecución de binarios con login válido de checks unitarios o CLI sin credenciales.

## Tasks

- [x] T1: Revalidar base y comportamientos CLI documentados: Confirmar origin/develop actual y preservar las diferencias entre proveedores.
- [x] T2: Completar implementación y pruebas del hardening aprobado: Aplicar únicamente S1-S4, incluyendo precedencia explícita para APIKey.
- [x] T3: Ejecutar gates y registrar evidencia: Anotar resultados reales, restricciones de autenticación y tamaño del PR en el PDD.

## Log

- L1: Task scaffolded for slug "harden-provider-cli-invocation": Endurecer invocaciones CLI de proveedores.


- L2: Implementación y verificación completadas en `cadb050`; el PDD queda en review a la espera de revisión del PR.
