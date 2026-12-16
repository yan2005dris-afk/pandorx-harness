# Task: [#8] Separar identidad persistente de Job y Attempt

Slug: separate-job-attempt-a08
Status: active
Date: 2026-12-16

## Context

Completar JOB-07 más allá de A13. A13 ya crea un Attempt por cada claim aceptado, con ID opaco y lease_generation independiente. Esta unidad definirá qué metadatos de ejecución pertenecen a Attempt, conservará los intentos previos, separará el snapshot del Job y decidirá la semántica de claim reclaim y reanudación humana. No duplicar prompts, outputs ni errores sensibles; no añadir reintentos, fallback de proveedor ni cambios de protocolo.

## Specs

- **S1 — Contrato Job/Attempt:** Job conserva identidad estable de solicitud, estado/snapshot actual y resultado terminal compatible. Attempt representa cada claim aceptado; conserva un ID inmutable y único dentro del Job, `lease_generation`, worker, proveedor/modelo efectivos y lifecycle propio. A13 ya crea una fila por claim aceptado; reclaims y claims tras una reanudación generan Attempt nuevo.
- **S2 — Historia y metadatos:** conservar Attempts anteriores sin sobrescribirlos. Registrar estado del Attempt, timestamps de inicio/finalización, código de resultado/error sanitizado y referencias a `lineage_id`/`step_id` cuando existan. No copiar task/prompt, question, answer, output, logs ni texto bruto de error.
- **S3 — Atomicidad y fencing:** creación de Attempt y claim permanecen atómicos. Cada actualización operativa del Attempt valida Job, Attempt, worker y generación vigente; una escritura con lease perdido no muta Job ni Attempt. Los cambios terminales de ambos registros y el evento durable existente se confirman juntos.
- **S4 — Compatibilidad y migración:** migrar schema v7 preservando los Attempts existentes y sin inferir ejecuciones históricas. Mantener APIs/CLI actuales del Job y definir la transición gradual a lecturas del Attempt sin cambiar protocolo externo.
- **S5 — Reanudación y resultado:** una reanudación humana o de revisión reencola el mismo Job; el siguiente claim crea un Attempt nuevo enlazado al lineage que se reanuda. El Job sigue mostrando el estado y resultado terminal actual; los metadatos de los Attempts previos son inmutables salvo completar su propio lifecycle.
- **S6 — Verificación:** migración v7→v8, equivalencia fresh/migrated, claim/reclaim/resume, carreras con conexiones SQLite independientes, rollback de claim/evento, fencing de Attempt obsoleto, fallos sanitizados y compatibilidad de consumidores existentes.

## Tasks

- [x] T1: Auditar writers/callers actuales de `delegation_attempts`, `Claim`, Complete/Fail, pausas, resume y eventos; registrar base y rutas exactas.
- [x] T2: Implementar S1-S3 y migración v7→v8 en una primera Work Unit (máximo 600 líneas).
- [ ] T3: Actualizar integraciones, compatibilidad y cobertura S4-S6 en Work Units apiladas (máximo 600 líneas cada una).
- [ ] T4: Registrar evidencia y mover el PDD a review tras completar las Work Units.

## Log

- L1: Task scaffolded for slug "separate-job-attempt-a08": [#8] Separar identidad persistente de Job y Attempt.
