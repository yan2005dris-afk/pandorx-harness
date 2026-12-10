# Composición del Contexto del Planner (RAG Determinista)

Este documento describe cómo se compone el prompt que recibe la fase `plan` (rol **Orchestrator**; antes Planner) durante la ejecución de flujos PDD (`pandorx run` y chat interactivo).

---

## 1. Orden de Composición del Prompt

Cuando se ejecuta el paso Planner (`runPlanner`), el prompt final se ensambla con tres bloques deterministas en el siguiente orden estricto:

```text
[1. Project Profile (opcional)]
{{project_profile}}

[2. Retrieved Context (opcional, si hay matches)]
## Retrieved context (project memory and previous lineages)
- [memory/decision] <Título> — <Snippet>
- [lineage/step] <Título> — <Snippet>

[3. Prompt Template Renderizado]
Produce a concrete, reviewable implementation plan. Request: {{task}}
Context: {{previous_output}}
Requested revisions: {{plan_feedback}}
```

Cada bloque presente se separa por un salto de línea doble (`\n\n`).

---

## 2. Motor de Búsqueda y Filtros

- **Mecanismo:** BM25 léxico local (`internal/project/search/engine.go`) con límite fijo de 5 resultados y ordenamiento determinista (Score DESC, empate resuelto por `Document.ID` ASC).
- **Fuentes:**
  1. `project_memory` (decisiones de arquitectura, convenciones y work logs).
  2. `lineages` (historial de flujos ejecutados, tareas y salidas selladas).
- **Tope de tamaño:** Máximo 4,000 bytes. Si el contenido supera este límite, se trunca limpiamente en el último borde de línea (`\n`) sin cortar runas UTF-8.
- **Tolerancia a fallos:** La búsqueda es una capa de enriquecimiento. Si la base está bloqueada o falla la recolección, el retriever retorna una cadena vacía y el flujo continúa con el prompt estándar sin fallar.
