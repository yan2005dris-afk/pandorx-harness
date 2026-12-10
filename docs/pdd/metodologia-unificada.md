# Metodología Pandorx: El Ciclo Unificado (SDD ➔ PDD ➔ ODD)

Este documento define la **metodología unificada de ingeniería para agentes de Pandorx**. No son métodos aislados ni procesos concurrentes en conflicto: es un **único ciclo continuo y gobernado** donde cada enfoque gobierna una fase específica del ciclo de vida del software con un rol asignado.

---

## 1. Arquitectura del Ciclo Unificado

```mermaid
flowchart TD
    subgraph FASE_SDD ["1. SDD (Spec-Driven) — 'El QUÉ'"]
        direction TB
        UserReq["Requerimiento Humano"] --> SpecDesign["Diseño de Especificación & Contratos"]
        SpecDesign --> Specs["pdd/tasks/<feature>.md (Specs S1..Sn)\n+ ADRs + types.go (Schemas)"]
    end

    subgraph FASE_PDD ["2. PDD (Plan-Driven) — 'El CÓMO'"]
        direction TB
        Specs --> PlanCreation["Elaboración de plan.md\n(7 Secciones + Riesgos)"]
        PlanCreation --> HumanApproval{Aprobación Humana}
        HumanApproval -- No --> PlanCreation
        HumanApproval -- Sí --> Worktree["Worktree Git Aislado\n[account]/[type]/[task]"]
        Worktree --> TDDExecution["Implementación TDD (Red-Green-Refactor)"]
        TDDExecution --> ApplyEvidence["apply.md (Comandos + Salida real)"]
    end

    subgraph FASE_ODD ["3. ODD (Outcome-Driven) — 'El RESULTADO'"]
        direction TB
        ApplyEvidence --> BinaryGates["Binary Gates Deterministas\n(AST complexity, Forbidden imports, Protected paths)"]
        BinaryGates -- Falla --> AutoReject["Rechazo Binario Inmediato"]
        BinaryGates -- Pasa --> LLMLenses["Revisión Multi-Lente\n(Arquitectura, Seguridad, Rendimiento, Convenciones)"]
        LLMLenses --> ReviewVerdict{Veredicto}
        ReviewVerdict -- Corrections <= 2 --> FixScope["Corrección Acotada"] --> TDDExecution
        ReviewVerdict -- Fallo Crítico / Agotado --> Escalated["Escalación al Humano"]
        ReviewVerdict -- Aprobado (GREEN) --> SealedReceipt["Recibo Sellado SHA-256\npandorx.review-receipt/v1"]
    end

    SealedReceipt --> MergeDevelop["Merge Seguro a develop"]
```

---

## 2. Los Roles y sus Responsabilidades

En Pandorx, cada parte de la tríada tiene un **rol tipado** con autoridad delimitada. Ningún agente salta de rol ni se auto-aprueba su trabajo:

| Fase | Metodología | Rol Responsable | Agente Típico | Responsabilidad Central | Artefacto Obligatorio |
|---|---|---|---|---|---|
| **1. Contrato** | **SDD** | **Architect / Specifier** | Humano + Orchestrator (Claude Opus / Antigravity) | Congelar requerimientos inmutables numerados ($S_1 \dots S_n$), schemas y ADRs. No escribe código ejecutable. | `pdd/tasks/<feature>.md`<br>`docs/decisions/ADR-xxxx.md`<br>`internal/<ctx>/types.go` |
| **2. Ruta** | **PDD** | **Planner & Implementer** | Planner (Humano/Orquestador) + Implementer (Junie / GPT-4 / Codex) | Planificar la ruta de ejecución en 7 secciones y ejecutar el código mediante TDD en worktree aislado. | `pdd/plan/<slug>.md` → `pdd/progress/<slug>.md`<br>Commits con `Risk:` |
| **3. Evidencia** | **ODD** | **Reviewer & Deterministic Gates** | Binary Gates (Go AST puro) + Reviewer (Gemini 4-lenses) | Evaluar con gates binarios matemáticos y lentes de auditoría. Emitir recibo firmado con hashes SHA-256. | `pdd/review/<slug>.md` → `pdd/archive/<slug>.md` (`Status: done`)<br>`pandorx.review-receipt/v1` |

Los documentos históricos en `pdd/active/` se leen solo por compatibilidad; el
flujo actual no crea ítems nuevos allí.

---

## 3. Protocolo de Ejecución Paso a Paso

### Paso 1: SDD (El Contrato)
1. Antes de cualquier plan, el Orquestador y el Humano formalizan la especificación de la funcionalidad en `pdd/tasks/<feature>.md`.
2. Cada requerimiento recibe un identificador formal inmutable: $S_1, S_2, \dots, S_n$.
3. Se congelan los tipos puros en `internal/<bounded-context>/types.go` sin dependencias de I/O ni proveedores externos.

### Paso 2: PDD (El Plan)
1. El Orquestador redacta `pdd/plan/<work-item>.md` referenciando explícitamente qué specs ($S_k$) cubre esta rebanada de trabajo.
2. El plan incluye las 7 secciones obligatorias:
   - §1 Contexto y requerimientos.
   - §2 Invariantes de arquitectura.
   - §3 Tipos y contratos afectados.
   - §4 Desglose de tareas TDD paso a paso.
   - §5 Matriz de riesgos y mitigación.
   - §6 Archivos a crear / modificar.
   - §7 Verificación y evidencia esperada.
3. **El humano revisa y aprueba el plan.** Sin aprobación explícita, no se delega a ningún implementador.
4. El trabajo se delega al rol `implementer` (`junie-lite` u otro) dentro de un worktree git temporal bajo la convención:
   `[account]/[type]/[task]` (e.g. `yan2005dris-afk/feat/login-endpoint`).
5. El implementador genera el código con pruebas en verde y registra la evidencia ejecutable en la sección 8 del documento vivo, que pasa a `pdd/progress/<work-item>.md`.

### Paso 3: ODD (El Resultado y la Evidencia)
1. **Paso por Binary Gates (Determinista, sin LLMs):**
   - El motor `internal/governance/gates/` ejecuta automáticamente:
     - `DiffGate`: Comprueba que no se hayan modificado paths protegidos (`docs/tesis/*`, `.git/*`) ni se exceda el scope permitido.
     - `ASTGate`: Evalúa que ninguna función supere el límite de complejidad ciclomática ni importe librerías prohibidas o CGO.
   - Si un Binary Gate falla con `SeverityError`, el trabajo se rechaza inmediatamente sin gastar tokens de revisión.
2. **Revisión Multi-Lente (Semántica):**
   - El rol `reviewer` analiza el diff contra 4 lentes ortogonales:
     - Lente 1: Cobertura contra los specs $S_n$.
     - Lente 2: Seguridad y manejo de fallos.
     - Lente 3: Performance, concurrencia y memory leaks.
     - Lente 4: Convenciones y limpieza de código.
3. **Veredicto y Sello:**
   - Si es aprobado, se redacta la sección 9 del documento vivo en `pdd/review/<work-item>.md` con veredicto `GREEN`.
   - El harness sella el recibo criptográfico `pandorx.review-receipt/v1` encadenando los hashes SHA-256 de cada invocación.
   - El trabajo queda listo para ser fusionado en `develop`.

---

## 4. Invariantes del Proceso
- **No spec $\to$ No plan:** No se puede planificar sin requerimientos $S_n$ numerados.
- **No plan $\to$ No code:** Ningún agente escribe código en `internal/` sin un `plan.md` aprobado por el humano.
- **No evidence $\to$ No review:** "Los tests pasan" no es evidencia; se exige la salida del terminal registrada en `apply.md`.
- **Gate Failure $\to$ Hard Stop:** Las fallas en los Binary Gates anulan el proceso de inmediato.
