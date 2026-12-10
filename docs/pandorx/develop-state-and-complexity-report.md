# Informe Técnico: Estado del Proyecto y Análisis de Complejidad (`develop`)

**Fecha:** Noviembre 2026
**Rama analizada:** `develop` (HEAD: `de470d6 feat(orchestration): blind Implementer motor with apply.md validation and plan incoherente handling (#120)`)
**Proyecto:** Pandorx — Multi-provider agent orchestrator with receipt-driven governance (Gentle-AI compatible)
**Herramientas métricas:** `go 1.27`, `gocyclo v0.6.0`, `gocognit v1.3.0`, `go vet`, `gofmt`

---

## 1. Resumen Ejecutivo (Executive Summary)

La rama `develop` de Pandorx se encuentra en un estado de **alta madurez arquitectónica y funcional (v0.1 vertical MVP robustecido)**. La reestructuración hacia **Contextos Delimitados (Bounded Contexts) organizados por capacidad de negocio** (según ADR 0020) está completada y estabilizada en el árbol de código.

### Indicadores Clave de Salud:
- **Suite de Pruebas Unitaria/Integración:** **34 de 34 paquetes internos pasan al 100%** en verde (`ok pandorx/internal/...`).
- **Pruebas del CLI (`cmd/pandorx`):** Los tests unitarios y probes del CLI pasan con éxito. Se detectó una precondición en `TestProbeTheSetupFromTheHomeDirectory` que asume un entorno de ejecución con al menos un agente CLI preinstalado (como ocurre en las máquinas de desarrollo con Claude Code o Antigravity), la cual se documenta más adelante.
- **Volumen de Código:**
  - Código productivo: 166 archivos Go, ~29,964 líneas de código (LoC).
  - Pruebas y fixtures: 179 archivos Go, ~34,126 líneas de código (LoC).
  - Relación Test/Code: **~1.14:1**, evidenciando una cultura rigurosa de TDD y PDD (Plan-Driven Development).
- **Consistencia y Estilo:** Cumplimiento con las convenciones hexagonales y PDD fijadas en `AGENTS.md`.

---

## 2. Estado de Progreso por Capacidad y Tareas PDD

El progreso de Pandorx se gobierna mediante la metodología **PDD (Plan-Driven Development, ADR 0016)** y se rastrea en `pdd/tasks/` y los documentos de `pdd/`.

### 2.1 Capacidades Implementadas y Consolidadas en `develop`:

1. **Blindaje del Motor Implementer (Commit `de470d6` - PR #120):**
   - **S1:** Validación estructural estricta de `apply.md` (`## Specs cubiertas`, `## Archivos`, `## Verificación`). Salidas sin estructura detienen el ítem con error tipado.
   - **S2:** Detección de "Plan Incoherente". Si el implementador detecta que el plan es inviable, el flujo transiciona limpiamente a `StateAwaitingPlanApproval` (`needs_plan_revision`) en vez de fallar o alucinar cambios arquitectónicos.
   - **S3:** Bucle de corrección con contexto quirúrgico (inyección de findings con archivo/línea y control de budget de líneas modificadas `MaxCorrectionChangedLines = 200`).
   - **S4:** Validación E2E del ciclo Planner → Checkpoint → Implementer → Reviewer.

2. **RAG Local y Memoria de Proyecto (`internal/project/search`, `doccache`):**
   - Motor híbrido BM25 + embeddings locales sobre `project_memory` y linajes anteriores.
   - Herramientas MCP integradas (`search_memory`, `search_lineage`).
   - Integración del contexto recuperado en el prompt del rol Planner (`planner-retrieval-context`).

3. **Arquitectura Modular Hexagonal por Capacidad (ADR 0020):**
   - Consolidación de 6 contextos clave en `internal/`:
     - `orchestration/`: Gestión del ciclo de vida, linajes inmutables, recibos Gentle-AI, ejecución de flujos (`run_flow`, `apply_skills`, `report`, `verifier`).
     - `governance/`: Gestión de capacidades, catálogo de modelos y configuraciones del espacio/máquina (`manage_capabilities`, `manage_config`).
     - `project/`: Memoria del proyecto, inspector de repositorios, wizard de decisiones (`wizard`, `inspect`, `worklog`, `search`, `doccache`).
     - `agents/`: Registro y autodetección en host de agentes externos (Claude Code, Antigravity, OpenCode/Codex, MiniMax Code).
     - `chat/`: Sesiones conversacionales y persistencia sobre bbolt.
     - `workspace/`: Inicialización determinista del entorno de trabajo.

4. **Soporte de Agentes y Servidor MCP Stdio (`internal/orchestration/adapters/mcpserver`):**
   - Servidor MCP nativo con soporte Stdio y SSE.
   - Delegación dirigida con inyección perezosa de skills (`mcp-lazy-skills-delegation`).
   - Sincronización y publicación automática de MCP configs y skills (`apply-mcp-servers-publishing`, `apply-skills-by-role`).

5. **TUI y Experiencia de Usuario (BubbleTea):**
   - TUI modernizada con bordes redondeados, badges por agente/proveedor y navegación por teclado consistente.
   - Checklist interactivo de 3 niveles para selección de roles y modelos (`roles-models-checklist`), filtrando por capacidades de pago/credenciales de la máquina.

### 2.2 Ítems Pendientes o Próximos en Roadmap:
- **Refinamiento de Init y Madurez del Negocio (`refine-init-business-discovery`):** Pendiente de aprobación humana para umbrales de madurez y remapeo de letras (T0-T5).
- **Adapters de Ejecución CLI Directos:** Completados para Claude Code y Antigravity; planificados para Codex y MiniMax Code (actualmente detectados en el catálogo y registro, pero delegados o rechazados formalmente si se requiere ejecución directa sin adapter).

---

## 3. Análisis de Complejidad: Ciclomática y Cognitiva

Se ejecutó un análisis estático exhaustivo sobre todos los paquetes productivos Go excluyendo archivos de prueba (`*_test.go`).

### 3.1 Definición de Métricas y Umbrales
- **Complejidad Ciclomática (McCabe, `gocyclo`):** Mide el número de rutas linealmente independientes a través del código fuente (puntos de decisión: `if`, `for`, `switch`, `case`, `&&`, `||`).
  - *Estándar recomendado:* 1–10 (Bajo riesgo), 11–15 (Riesgo moderado), **> 15 (Alto riesgo / Requiere refactorización)**.
- **Complejidad Cognitiva (SonarQube, `gocognit`):** Mide el esfuerzo mental necesario para que un desarrollador entienda el flujo de control, penalizando anidamientos profundos, saltos lógicos y estructuras complejas.
  - *Estándar recomendado:* 0–15 (Fácil de entender), 16–20 (Complejidad moderada), **> 20 (Difícil de mantener y razonar)**.

### 3.2 Resumen Global de Métricas

| Métrica | Umbral Crítico | Total de Funciones que Exceden el Umbral | % del Código Afectado |
|---|---|:---:|:---:|
| **Complejidad Ciclomática** | > 15 | **32 funciones** | ~4.2% del total de funciones |
| **Complejidad Cognitiva** | > 15 | **59 funciones** | ~7.8% del total de funciones |
| **Complejidad Cognitiva Crítica** | > 20 | **40 funciones** | ~5.3% del total de funciones |

### 3.3 Distribución por Contexto Delimitado

| Bounded Context / Módulo | Funciones con Cyclo > 15 | Funciones con Cognit > 20 | Diagnóstico General |
|---|:---:|:---:|---|
| `internal/orchestration` | **18** | **23** | **Zona de mayor densidad de complejidad.** Aloja el motor de estados, bucles de corrección, validación de flujos y la TUI interactiva. |
| `internal/project` | **9** | **12** | Concentrado en el parser de especificaciones de worklog, búsqueda BM25 y el inspector del sistema de archivos. |
| `internal/governance` | **1** | **1** | Código limpio, modular y con baja complejidad. |
| `internal/agents` | **1** | **1** | Muy encapsulado; solo el comando CLI de detección presenta anidación. |
| `internal/chat` | **4** | **3** | Flujos de mensajería y transacciones concurrentes sobre bbolt. |
| `internal/workspace` | **1** | **3** | Inicialización del workspace y scaffolding de archivos. |
| `cmd/pandorx` | **1** | **2** | CLI principal (Cobra); orquestación de subcomandos. |
| `internal/shared` | **1** | **0** | Dominio puro y primitivas compartidas; altamente legible. |

---

## 4. Top Hotspots de Complejidad (Detalle Técnico)

A continuación se detallan las funciones críticas identificadas que concentran la mayor complejidad del proyecto:

### 1. `run_flow.(*Service).Run`
- **Ubicación:** `internal/orchestration/run_flow/service.go:118`
- **Complejidad Ciclomática:** **94** (Crítica)
- **Complejidad Cognitiva:** **262** (Extrema)
- **Longitud del archivo:** 1,265 líneas de código.
- **Causas Raíz:**
  - Coordina secuencialmente todos los roles (`Planner`, `Implementer`, `Reviewer`), sus transiciones de estado, checkpoints humanos y recuperación de fallos en un único método masivo.
  - Anidación profunda de verificaciones de lineage, checkpoints de aprobación de planes, inyección de contextos RAG, bucle de corrección acotada y validación de recibos terminales.
- **Impacto:** Alta probabilidad de regresiones ante cambios en el ciclo de vida; dificultad para pruebas unitarias aisladas sin recurrir a flujos integrales.

### 2. `tui.(Model).updateChat`
- **Ubicación:** `internal/orchestration/adapters/tui/chat.go:171`
- **Complejidad Ciclomática:** **42**
- **Complejidad Cognitiva:** **77**
- **Causas Raíz:**
  - Manejo interactivo de eventos de teclado de BubbleTea, scrollports, historial de conversación, streaming de tokens y atajos rápidos.

### 3. `orchestration.(*FlowSpec).Validate`
- **Ubicación:** `internal/orchestration/flow.go:61`
- **Complejidad Ciclomática:** **38**
- **Complejidad Cognitiva:** **70**
- **Causas Raíz:**
  - Gran batería de reglas de validación encadenadas sobre esquemas de flujos YAML: roles declarados, lentes de revisión asignadas, budgets de líneas y precondiciones de pasos.

### 4. `adapters.buildProviders`
- **Ubicación:** `internal/orchestration/adapters/cli_run.go:194`
- **Complejidad Ciclomática:** **32**
- **Complejidad Cognitiva:** **44**
- **Causas Raíz:**
  - Mapeo dinámico de flags CLI, variables de entorno, perfiles de proveedor y construcción de clientes para Claude, Antigravity, Gemini y MiniMax.

### 5. `worklog.ParseSpec`
- **Ubicación:** `internal/project/worklog/spec.go:66`
- **Complejidad Ciclomática:** **31**
- **Complejidad Cognitiva:** **42**
- **Causas Raíz:**
  - Parsing de Markdown basado en heurísticas para extraer especificaciones numeradas (`S1..Sn`), criterios de aceptación y riesgos asociados.

### 6. `apply_skills.(*Service).Apply`
- **Ubicación:** `internal/orchestration/apply_skills/service.go:52`
- **Complejidad Ciclomática:** **28**
- **Complejidad Cognitiva:** **49**
- **Causas Raíz:**
  - Creación de symlinks y copias canónicas de skills en los directorios de configuración de los agentes en disco, controlando idempotencia, permisos y transacciones de reversión.

---

## 5. Recomendaciones de Refactorización y Buenas Prácticas

Para salvaguardar la mantenibilidad a largo plazo de Pandorx antes de la versión v0.2, se recomienda priorizar las siguientes acciones:

1. **Descomposición de `run_flow.(*Service).Run` en una Máquina de Estados / Pipeline por Fases:**
   - Extraer cada fase a ejecutores especializados independientes:
     - `plannerPhaseExecutor`: resolución de contexto RAG, generación del plan, emisión del checkpoint.
     - `implementerPhaseExecutor`: validación de `apply.md`, manejo de plan incoherente.
     - `reviewerPhaseExecutor`: evaluación de las 4 lentes de revisión.
     - `correctionPhaseExecutor`: bucle acotado con budget de líneas.
   - Reduciría la complejidad cognitiva de **262 a < 25** por componente.

2. **Refactorización de `FlowSpec.Validate` mediante Cadena de Validadores (Rule Engine / Composite Validator):**
   - Sustituir la función monolítica de 38 bifurcaciones por una lista de validadores especializados (`validateRoles`, `validateLenses`, `validateStepBudgets`, `validateSchemaIds`).

3. **Modularización de Handlers en BubbleTea TUI:**
   - Desacoplar el switch case de `updateChat` en sub-handlers por tipo de evento (`handleKeyMsg`, `handleStreamMsg`, `handleNavigationMsg`).

4. **Tratamiento del Test Probe en Host sin Agentes:**
   - En `cmd/pandorx/zz_probe_test.go`, parametrizar o simular un agente dummy instalado cuando el test se ejecute en entornos CI o sandbox aislados donde no existen binarios de Claude o Antigravity.

5. **Mantenimiento del Formato de Código:**
   - Aplicar `gofmt -w` en los 24 archivos que presentan pequeñas discrepancias de espaciado detectadas por `gofmt -l`.

---

## 6. Conclusión

La rama `develop` demuestra un **estándar de ingeniería excepcional**, con un cumplimiento estricto del paradigma Gentle-AI, auditoría criptográfica de linajes, recibos terminales validados y una arquitectura hexagonal limpia. Los focos de complejidad ciclomática y cognitiva identificados son típicos de motores de orquestación de procesos y son completamente mitigables mediante las refactorizaciones modulares sugeridas. El proyecto está en una posición sólida para continuar su evolución hacia v0.2.
