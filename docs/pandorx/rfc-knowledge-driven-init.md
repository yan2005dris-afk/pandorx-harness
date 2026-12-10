# RFC / Plan de Arquitectura: Knowledge-Driven Development (KDD) en `pandorx init`

**Estado:** Aprobado / Especificación Cerrada  
**Autor:** Antigravity (Senior Architect)  
**Fecha:** 2026-11-04  
**Referencia:** AWS Builder Center — *¿Qué es Knowledge-Driven Development y por qué la IA lo necesita?*  

---

## 1. Motivación y Diagnóstico

### El Problema de la IA sin Contexto de Negocio
Cuando un agente de IA (Claude Code, Jules, OpenAI Codex, MiniMax mcode) recibe una tarea, únicamente tiene acceso al código fuente actual y a las instrucciones inmediatas del prompt.
El problema fundamental identificado por la metodología **Knowledge-Driven Development (KDD)** es:
> **"El código muestra QUÉ hace el sistema, pero jamás el PORQUÉ."**

Un agente puede generar código sintácticamente perfecto y hacer pasar los tests unitarios, pero:
1. **Viola reglas de negocio no explícitas:** Ignora por qué un cálculo impositivo o validación existe, refactorizándolo o eliminándolo por considerarlo "código muerto".
2. **Rompe invariantes arquitectónicos:** Cambia una estrategia de concurrencia, introduce llamadas acopladas o viola la arquitectura hexagonal porque "era más directo".
3. **Amplifica la ambigüedad:** Cuanto más rápido codifica la IA sin conocer el propósito del sistema, más rápido desvía el proyecto de su valor real.

### Estado Actual de `pandorx init`
Actualmente, `pandorx init` ejecuta un wizard interactivo de 8 etapas técnicas:
- `system_nature`, `scope_mvp`, `concurrency_load`, `data_architecture`, `auth_security`, `testing_strategy`, `infrastructure_deployment`, `observability`.

Aunque captura decisiones de arquitectura mediante `Decision` (`internal/project/decision.go`), el resultado en disco se limita a un documento plano (`pdd/context/project-context.md`) y registros en BoltDB. Faltaba una estructura formal donde el conocimiento y las justificaciones se materialicen como restricciones sagradas de negocio y diseño para los agentes.

---

## 2. Decisiones de Arquitectura y Cierre de Huecos

Tras la revisión técnica del diseño contra el arnés actual (PDD, ADR 0016, ADR 0020), se fijan las siguientes definiciones:

### 2.1 Modelo de Datos: Extensión de `Decision`
En lugar de crear structs paralelos (`BusinessRule`, `DomainTerm`) que dupliquen persistencia en BoltDB, se extiende `Decision` en `internal/project/decision.go`:
```go
type Decision struct {
    Category      string     `json:"category"`
    Stage         Stage      `json:"stage"`
    Option        string     `json:"option"`
    Content       string     `json:"content"`
    Justification string     `json:"justification,omitempty"` // POR QUÉ de negocio
    Guardrails    []string   `json:"guardrails,omitempty"`    // Restricciones inviolables para la IA
    Source        string     `json:"source"`
    Evidence      []Evidence `json:"evidence,omitempty"`
    FollowUps     []FollowUp `json:"follow_ups,omitempty"`
    UpdatedAt     time.Time  `json:"updated_at"`
}
```
*Compatibilidad:* Los nuevos campos son opcionales (`omitempty`), preservando 100% de retrocompatibilidad con las bases de datos existentes.

### 2.2 Fuente de Verdad y Materialización
- **Fuente de verdad canónica:** Las `Decision` persistidas en BoltDB y los ADRs Markdown generados en `pdd/context/architecture/decisions/`.
- **Compilación unificada:** `pdd/context/project-context.md` pasa a ser una **vista materializada/compilada** generada automáticamente a partir de las decisiones. Los agentes de IA leen `project-context.md` como índice ejecutivo rápido y consultan los ADRs individuales cuando necesitan profundizar. No hay divergencia entre documentos.

### 2.3 Captura del "Por Qué" mediante Follow-ups Existentes
No se sobrecarga el wizard con decenas de pasos. Se aprovecha el motor de `FollowUps` en `internal/project/stages.go`:
- Se enriquecen los follow-ups de las 3 etapas más críticas:
  - `scope_mvp`: amplía `scope_mvp.constraints` para capturar explícitamente `guardrails` de negocio y glosario de términos protegidos.
  - `data_architecture`: captura la justificación del aislamiento transaccional y reglas de consistencia de datos.
  - `auth_security`: captura el modelo de permisos y restricciones de acceso inviolables.

### 2.4 Ubicación del Paquete y Capas (ADR 0020)
Siguiendo la arquitectura hexagonal por capabilities:
- **Capability:** `internal/project/kdd/`
  - `artifact_writer.go`: Puerto que define la persistencia en el sistema de archivos del workspace (`pdd/context/`).
  - `service.go`: Caso de uso que toma las `[]Decision` persistidas y compila los ADRs y el `project-context.md`.
- **Adaptador:** `internal/project/adapters/fs/artifact_writer_fs.go`.

### 2.5 Lente `review-business-invariants` en el Reviewer
- **Condicional:** Se activa automáticamente solo cuando el proyecto posee guardrails o invariantes declarados.
- **Severidad:** Si el código bajo revisión altera un contrato protegido o regla de negocio documentada en un ADR, el hallazgo se clasifica como `blocking`.

---

## 3. Estructura Canónica de Artefactos Generados

```text
pdd/context/
├── business/
│   ├── domain-glossary.md        # Lenguaje Ubicuo: términos que la IA no debe renombrar
│   └── business-rules.md         # Reglas de Negocio Sagradas: qué está prohibido romper
├── architecture/
│   ├── invariants.md             # Invariantes Técnicos: puertos, capas, concurrencia
│   └── decisions/                # ADRs vivos compilados desde Decision
│       ├── ADR-0001-system-nature.md
│       ├── ADR-0002-data-architecture.md
│       └── ...
└── project-context.md            # Síntesis ejecutiva compilada automáticamente
```

---

## 4. Plan de Implementación por Fases (Roadmap)

### Fase 1: Modelo y Generadores KDD (`internal/project/kdd`)
1. **WU1 — Extensión de Dominio:** Añadir `Justification` y `Guardrails` a `Decision` en `internal/project/decision.go` con tests de serialización.
2. **WU2 — Generador KDD:** Implementar `internal/project/kdd/` con el compilador a Markdown (`pdd/context/architecture/decisions/` y `pdd/context/project-context.md`).
3. **WU3 — Integración en Init:** Conectar `pandorx init` para que al finalizar el wizard o en `--bare` ejecute el generador KDD.

### Fase 2: Wizard Enriquecido e Invariantes
1. **WU4 — Follow-ups Contextuales:** Configurar las preguntas de justificación y guardrails en `internal/project/stages.go`.
2. **WU5 — Propuesta Automática en Proyectos Existentes:** El inspector (`internal/project/inspect/`) detecta patrones y precarga borradores de invariantes para confirmación del usuario.

### Fase 3: Integración en el Flujo de Agentes
1. **WU6 — Inyección de Contexto en Prompts:** Pasar invariantes a los prompts de Orchestrator (fase plan) e Implementer en `internal/orchestration/`.
2. **WU7 — Lente de Review:** Implementar la lente `review-business-invariants` en el reviewer de Pandorx.
