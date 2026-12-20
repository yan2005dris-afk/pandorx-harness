# ADR 0051: Layout interno por paquetes de capacidad/dominio con hexagonal selectiva

- **Status:** Accepted (enmienda [ADR 0027](0027-domain-app-adapters-context-layout.md); la reemplaza operativamente al cierre de #285)
- **Date:** 2026-12-20
- **Deciders:** Pandorx project owner
- **Work item:** `internal-layout-refactor` ([#285](https://github.com/yan2005dris-afk/pandorx-harness/issues/285))
- **Related:** [ADR 0013](0013-folder-structure-bounded-contexts.md), [ADR 0020](0020-modular-packages-by-capability.md), [ADR 0027](0027-domain-app-adapters-context-layout.md), [ADR 0050](0050-harness-core-multiple-clients.md)

## Contexto

ADR 0027 impuso una simetría de tres carpetas (`domain/`, `app/`, `adapters/`) en cada contexto acotado de `internal/`. Tras varios meses de uso, el árbol tiene 113 paquetes repartidos en 9 contextos, repite `domain/` nueve veces, `sqlite/` seis y `fs/` cinco, y acumula 614 imports con alias. La simetría obligatoria también empujó código auxiliar a `adapters/` y provocó que paquetes `app/` importen adaptadores directamente (`apply_skills -> adapters/fs`, `status -> adapters/artifacts`) y que `shared/platform/pbt` dependa en sentido inverso de `orchestration/domain`.

ADR 0020 ya había definido la organización por capacidad para este mismo código; ADR 0027 la sustituyó por capas rígidas por contexto. La experiencia muestra que la capa correcta depende del tamaño y de la naturaleza del contexto, no de una plantilla única.

## Decisión

### D1. El paquete de primer nivel en `internal/` es el dominio o la capacidad

El layout objetivo agrupa el código por capacidad con nombre propio, no por capa:

```text
internal/
├── cli/  tui/  ipc/          # superficies y transporte
├── sqlite/  state/          # infraestructura transversal pequeña
├── workspace/  agents/  config/  memory/  pdd/
├── jobs/  chat/  runner/
└── provider/                # única frontera hexagonal completa
    ├── provider.go          # Provider, CapabilityReporter, Materializer
    ├── cliexec/  claude/  codex/  gemini/  antigravity/  ...
```

`cmd/pandorx/main.go` queda como *composition root* (<100 líneas): construye las dependencias y delega en `internal/cli`. `studio/` sigue siendo el cliente Wails del mismo protocolo.

### D2. Hexagonal selectiva: puertos solo donde hay polimorfismo real

- Se conservan interfaces y subpaquetes donde existe más de una implementación o una frontera externa costosa: `provider/` (múltiples proveedores LLM), `Prompter`, `CommunityProvider` y los lectores de fuentes externas de memoria.
- **No** se añaden interfaces de una sola implementación para el sistema de archivos, SQLite embebido ni para helpers puros: se usa la implementación concreta y se mantiene el tipo en el paquete que lo consume.
- Los contextos pequeños (`workspace`, `agents`, `state`, `chat`) colapsan a paquetes planos; los grandes conservan subpaquetes solo cuando aíslan una capacidad real.

### D3. Reglas de import verificadas automáticamente

Un test de guardia (`internal/arch_guard_test.go`) lee el grafo con `go list` y falla si se rompe alguna regla (solo imports de producción; los tests pueden usar adaptadores y fakes):

| Regla | Significado |
|---|---|
| `domain` solo importa `domain` | el núcleo no conoce app ni adapters |
| `app` no importa `adapters` | la app habla con puertos; el composition root inyecta |
| `shared` solo importa `shared` | nada compartido apunta de vuelta a un contexto |
| negocio no importa `cli`/`tui` | solo `cmd/` y las propias superficies las conocen |

La regla `app -> adapters` mantiene una línea base explícita y documentada con dos fugas preexistentes del contexto `pdd` (`governance/app/apply_hooks` y `pdd/app/refinement` hacia `pdd/app/pdd_doctor/adapters/git`), fuera del alcance de WU0 y que desaparecen al colapsar `internal/pdd` en WU7. La línea base solo puede decrecer: una entrada obsoleta hace fallar el test.

### D4. Migración incremental, sin cambios de comportamiento

El árbol se migra por Work Units (`WU0..WU14`, ver `pdd/progress/internal-layout-refactor.md`): cada unidad mueve uno o pocos paquetes y deja `go test ./...` y `go vet ./...` en verde. No se reescriben reglas de negocio, no se alteran esquemas SQLite ni contratos CLI/JSON/IPC. `develop` no se toca: el trabajo vive en la rama `refactor/internal-layout` y su worktree.

En WU0 se corrigen las fugas existentes sin cambiar comportamiento:

- Los helpers de bloque TOML de MCP para Codex y el escritor de comandos de agente se mueven junto a su único consumidor, `apply_skills`, que ya realiza I/O de ficheros; `adapters/fs` deja de ser importado por la app.
- El puerto de `project/app/status` declara su propio `WorkItemRef` y el adaptador de `cmd/pandorx` convierte desde `artifacts.WorkItemRef`.
- `shared/platform/pbt` se mueve a `internal/testutil/pbt`: es un helper solo de test y deja de invertir la dependencia desde `shared/`.

### D5. Gobierno documental

Este ADR enmienda ADR 0027. ADR 0027 pasa a *Superseded* cuando WU14 cierre la migración y el árbol objetivo esté completo. `README.md` y la documentación de estructura se actualizan en ese cierre.

## Consecuencias

- Menos paquetes en `internal/` (objetivo ~25-35), menos imports con alias y nombres de paquete que dicen qué hacen.
- Las fronteras dejan de depender de la disciplina: el test de guardia las comprueba en cada `go test`.
- Convivencia temporal de dos layouts durante la migración; se mitiga con una rama y worktree dedicados, rebase periódico sobre `develop` y unidades pequeñas y verificables.
- La línea base del guardia hace visible la deuda restante en lugar de esconderla.
