# Metodología Pandorx: La Tríada SDD ➔ PDD ➔ ODD

Pandorx articula el rigor de ingeniería para agentes de software autónomos mediante la integración sinérgica de tres metodologías disciplinadas:

```mermaid
flowchart LR
    SDD["1. SDD\n(Spec-Driven Development)\n'El QUÉ'"] --> PDD["2. PDD\n(Plan-Driven Development)\n'El CÓMO'"]
    PDD --> ODD["3. ODD\n(Outcome-Driven Development)\n'El RESULTADO'"]
    ODD --> Receipt["Receipt Sellado\npandorx.review-receipt/v1"]
```

---

## 1. SDD (Spec-Driven Development) — La Autoridad del Contrato
- **Propósito:** Congelar las invariantes, schemas y contratos de interfaz antes de planificar o escribir código.
- **Artefactos en Pandorx:**
  - `docs/decisions/ADR-xxxx.md` (decisiones de arquitectura MADR).
  - `pdd/tasks/<feature>.md` con especificaciones numeradas e inmutables ($S_1 \dots S_n$).
  - `types.go` y constantes de esquema JSON (`Schema...`) en la raíz de cada bounded context (`internal/<context>/`).
- **Principio clave:** Ningún plan se aprueba si no cita de manera explícita los requisitos $S_n$ del spec.

---

## 2. PDD (Plan-Driven Development) — La Autoridad de la Ruta
- **Propósito:** Acotar el trabajo del agente en rebanadas atómicas de ejecución aprobadas exclusivamente por el humano.
- **Artefactos en Pandorx:**
  - `pdd/active/<work-item>/plan.md` con las 7 secciones obligatorias (Contexto, Tipos, Tareas, Archivos, Riesgos, Criterios de Aceptación, Verificación).
  - Commits en slices atómicos con etiqueta obligatoria `Risk: <item N / none>`.
  - Trabajo aislado en worktrees git (`[account]/[type]/[task]`).
- **Principio clave:** Ningún agente escribe código de producción sin un plan previo aprobado por el humano.

---

## 3. ODD (Outcome-Driven Development) — La Autoridad de la Evidencia
- **Propósito:** Exigir evidencia binaria e irrefutable de que el comportamiento observable cumple con las invariantes deseadas y evita las negativas.
- **Artefactos en Pandorx:**
  - `pdd/active/<work-item>/apply.md`: Cita textual de comandos ejecutados y su salida observada (*"The tests pass"* no es evidencia; el log sí lo es).
  - `pdd/active/<work-item>/review.md`: Evaluación con lentes ortogonales (Arquitectura, Seguridad, Rendimiento, Convenciones) con veredicto estricto (`GREEN` o corrección acotada).
  - Binary Gates deterministas (`internal/governance/gates/`): Complejidad ciclomática AST, filtrado de imports y protección hermética de archivos (`docs/tesis/*`).
  - Sello criptográfico: Emisión de recibos `pandorx.review-receipt/v1` encadenando hashes SHA-256 de cada invocación.
- **Principio clave:** Si no hay evidencia observable de éxito o si se viola una invariante negativa, la tarea está reprobada.

---

## 4. Matriz de Roles y Responsabilidades

| Metodología | Rol Principal en Pandorx | Agente / Proveedor Típico | Herramienta Clave |
|---|---|---|---|
| **SDD** | **Architect / Specifier** | Claude Opus / Antigravity | `pdd/tasks/`, JSON schemas, ADRs |
| **PDD** | **Planner / Orchestrator** | Claude / GPT-4 / Antigravity | `pdd/active/<work-item>/plan.md` |
| **ODD** | **Reviewer & Binary Gates** | Gemini (4 lentes) + Go AST puro | `gates.GovernanceEngine`, `apply.md`, `review.md` |
