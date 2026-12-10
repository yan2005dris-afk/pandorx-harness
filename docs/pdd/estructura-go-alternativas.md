# Alternativas de estructura de carpetas en Go

Fecha: 2026-10-30 · Estado: propuesta para discusión (no aprobada) · Ámbito: la estructura de `internal/` en pandorx

## La pregunta

¿Debería pandorx abandonar la estructura de tres slots (`domain/`, `application/`, `adapters/`) que fija el ADR 0013, y adopts una estructura por feature al estilo Go — `user.go` como dominio, `service.go` como facade, los casos de uso en una carpeta aparte, `postgres/user.go` para las consultas y `handler.go` con sus tests?

## Veredicto

La dirección es correcta y es la que la comunidad Go recomienda con más fuerza, pero **la propuesta necesita una corrección estructural para no crear un ciclo de importación**. Corregida, es viable y estrictamente mejor que lo que hay hoy.

## Lo que dice la comunidad

El consenso en r/golang es que la estructura de carpetas en Go es una convención, no una arquitectura, y que lo que importa son los límites de paquete:

> *"Folder layout isn't critical in Go; I've seen many different arrangements. If something doesn't work well, you can simply reorganize the files. 'Folder Layout' carries no significance on Go. Proper package boundaries matter. Concentrate on those, not on 'folder layout'."*
> — [r/golang, "Is this folder structure good for go?"](https://www.reddit.com/r/golang/comments/1j6k1ky/is_this_folder_structure_good_for_go/)

> *"Do not think about a certain folder layout as being 'clean architecture'. Folder layouts are conventions (for humans or for tools), they do not reflect the architecture of your application."*
> — [r/golang, "folder structure and filename conventions under clean architecture"](https://www.reddit.com/r/golang/comments/8vubrq/folder_structure_and_filename_conventions_under/)

Sobre qué sí es idiomático, el mismo hilo cita a Ben Johnson:

> *"Go packages are not classes and not files, they package stuff that 'belongs together'. Your different models do not belong together (they are different models). Your services do not belong together. But everything about your users belong together: There are user models, user services and user repos and user controllers and user whatnots. The user services work with user models and user repos and user controllers. So these thing belong together and thus make up a package user."*
> — [r/golang, "folder structure and filename conventions under clean architecture"](https://www.reddit.com/r/golang/comments/8vubrq/folder_structure_and_filename_conventions_under/)

Y sobre dónde va la interface:

> *"If you define interfaces where you want to use them, you'll get interfaces that are much more focused, easier to implement in tests (if you need to) as mocks, etc."*
> — [mismo hilo](https://www.reddit.com/r/golang/comments/8vubrq/folder_structure_and_filename_conventions_under/)

Coincide con lo que dice la [documentación oficial de Go sobre organizar un módulo](https://go.dev/doc/modules/layout): un paquete es un directorio, todos sus archivos declaran el mismo `package`, y `internal/` restringe quién puede importarlo. También con [Go 101](https://go101.org/article/packages-and-imports.html): *"A code package may consist of several source files. These files are located in the same folder."*

### La referencia canónica

**Ben Johnson, "Standard Package Layout"** (el artículo más citado del tema) propone cuatro tenets:

1. El paquete raíz es para los tipos del dominio.
2. Los subpaquetes se agrupan **por dependencia**.
3. Un subpaquete `mock` compartido.
4. El paquete `main` ata las dependencias.

Su layout para un caso de usuarios es exactamente la forma que se está evaluando aquí: el dominio en la raíz del paquete, los adapters en subpaquetes nombrados por tecnología (`postgres`), y el `main` inyectando las dependencias ([artículo](https://medium.com/@benbjohnson/standard-package-layout-7cdbc8391fc1), [espejo con el código](https://juejin.cn/post/6844903556261085197)).

Ben Johnson及市场 más tarde publicó ["Packages as layers, not groups"](https://www.gobeyond.dev/), donde propone **una cosa que el layout actual ya hace bien**: organizar por *capas de dependencia* en lugar de por grupos de archivos. Ese es, exactamente, el argumento a favor de `domain/` / `application/` / `adapters/`.

### La variante más extendida en producción

**Ardan Labs** (`github.com/ardanlabs/service`, 4.1k estrellas) usa el patrón "app layer":

```
api/           # contratos: tipos e interfaces
app/<recurso>/# la implementación de la aplicación
```

Con esa forma, el `handler` consume `api.UserService` (la interface), no la implementación concreta — el mismo desacoplamiento que se busca aquí, pero sin directorios por technology en el medio.

También es consistente con el consejo de [oneuptime](https://oneuptime.com/blog/post/2026-01-07-go-project-structure/view): *"Define interfaces in the package that uses them, not the package that implements them."*

## La corrección estructural: por qué la propuesta tal cual no compila

La propuesta original coloca el facade (`service.go`) **en el mismo paquete** que el dominio (`user.go`), mientras que los casos de uso viven en un subdirectorio que necesita el dominio.

Eso produce un ciclo de importación. Verificado empíricamente:

```console
$ go build ./...
package example.com/ciclo/users
	imports example.com/ciclo/users/service from facade.go
	imports example.com/ciclo/users from service.go: import cycle not allowed
```

La causa es precisa: el facade necesita el subpaquete `service`, y `service` necesita el tipo `User` del paquete raíz. Go no admite ciclos entre paquetes.

### La solución

El dominio y el facade **no pueden vivir en el mismo paquete** si hay un subpaquete que depende del dominio. La forma que sí compila — verificada:

```text
internal/users/
  api/
    user.go          package api    → User, Repository, Service (interfaces y tipos)
  service/
    service.go       package service → la implementación, importa api
  postgres/
    user.go          package postgres→ implementa api.Repository, importa api
  handler/
    handler.go       package handler → el transporte, importa api
  facade.go          package users   → re-exporta api con alias de tipo
```

```console
$ go build ./...
BUILD OK — sin ciclo
$ go vet ./...
VET OK
$ go list ./...
example.com/correcto/users
example.com/correcto/users/api
example.com/correcto/users/handler
example.com/correcto/users/postgres
example.com/correcto/users/service
```

El trick del `facade.go` con **alias de tipo** (`type Service = api.Service`) es lo que permite mantener la fachada que se pidió (`users.Service`) sin crear el ciclo: la fachada no contiene lógica, sólo re-nombra tipos. Es el mecanismo de [Go 101](https://go101.org/article/packages-and-imports.html) sobre alias de tipos y la forma en que la propuesta de [Ardan Labs](https://github.com/ardanlabs/service) resuelve el mismo problema en su capa `api/`.

### El detalle que decide el nombre del directorio

La convención de Go es que **el nombre del directorio y el del paquete coincidan**, porque el nombre del paquete es lo que el usuario ve al importar ([Go 101](https://go101.org/article/packages-and-imports.html)): *"for a library package, it will make package users confused if the name of the package is different from the name of the folder."*

Esto tiene una consecuencia directa para pandorx: `manage_config/` declara `package manage_config`, con underscore. Hoy se importa con un alias (`govdomain`, `orchdomain`, `sdomain`) porque el nombre de paquete real es `domain` en siete directorios distintos. Ese es el stuttering que se quiere eliminar.

Con la estructura por feature, cada directorio es un paquete con nombre propio y **no hay stuttering**: `users.User`, `lineage.Lineage`, `config.Config`. El alias desaparece porque ya no hay siete paquetes llamados `domain`.

## La estructura comparada

| | Actual (ADR 0013) | Recomendada |
|---|---|---|
| Unidad | Capa dentro de contexto | Feature (caso de uso) |
| Dominio | `domain/` compartido por el contexto | con el caso, o en `state/` / `lineage/` si cruza |
| Caso de uso | `application/<caso>/` | `<feature>/` en la raíz del contexto |
| Port | `.port.go` junto al caso | `port.go` en el mismo paquete |
| Adapter | `adapters/<tecnología>.go` | `<tecnología>/` si hay familia, archivo si no |
| Transversal | `shared/` genérico | `state/`, `lineage/` con nombre propio |
| Fachada | no existe | alias de tipo en la raíz del contexto |
| Paquetes | 44 | ~45-55 (frente a los ~70-80 de la variante api/+service/) |
| Alias de stuttering | **129** | **~0** |

## Lo que esto implica en pandorx

### Lo que gana

- **Se acaban los 129 alias** (`govdomain.Lineage` → `lineage.Lineage`). Es el beneficio más inmediato y verificable.
- Cada caso de uso es navegable de un vistazo: `internal/lineage/` contiene todo lo de lineage.
- Los ports siguen junto a quien los usa, que es la regla que la comunidad repite (`interfaces donde se usan, no donde se implementan`).
- La frontera de dependencias se conserva: `service` depende de `api`, `postgres` depende de `api`, `api` no depende de nada.

### Lo que cuesta

- **Un rename de ~190 archivos** con imports cruzados entre contextos. Mecánico, pero grande.
- **Reubicación de los tipos compartidos.** `internal/shared/domain/state.go` (la máquina de estados) cruza contextos: la usan orchestration, project y chat. Necesita un destino explícito, o It'll finish as an orphan.
- **Un ADR nuevo.** El 0013 está `Accepted` y gobierna la estructura. Cambiarla requiere sustituirlo, no enmendarlo de palabra.
- **El `AGENTS.md` y el `README.md` quedan desactualizados** — ya lo están hoy (describen `cmd/pandorx-gui/` y `desktop.go`, que no existen). El cambio de estructura obliga a arreglarlos en el mismo trabajo.
- **38.7 % de cobertura en `internal/orchestration/adapters`.** Un rename de esa magnitud sin red de tests es una apuesta.

### El riesgo que hay que medir primero

`docs/pdd/arquetipos.md:118-120` lo dice de forma explícita:

> *"migrar de arquetipo es una decisión propia, con su plan y su work item, nunca un efecto colateral de implementar una feature."*

Y la regla que gobierna la decisión de estructura (`arquetipos.md:114`):

> *"Regla, antes que cualquiera de los dos patrones: en un proyecto que ya tiene una estructura, el arquetipo no la reemplaza."*

Es decir: hoy manda el ADR 0013. Cambiarlo es legítimo, pero es un work item propio.

## La comparación que faltaba: qué está mal hoy

La estructura actual no está mal por lo que hace, sino por dos efectos colaterales que el ADR no anticipó:

1. **El stuttering.** Siete directorios `domain/` → siete paquetes `domain` → 129 alias para desambiguar. El ADR 0013 dice "dominio: tipos puros" pero no dice "un vocabulario con nombre propio por contexto". Ese hueco es el que produce el dolor.

2. **El caso de uso se pierde de vista.** `internal/project/application/worklog/` contiene el caso de uso; sus tipos están en `internal/project/domain/` (lejos); su adapter en `internal/project/adapters/bbolt.go` (lejos). Para entender "worklog" hay que saltar a tres directorios.

## La estructura que se recomienda

Después de medir las dependencias reales del árbol actual, la recomendación no es "estructura por feature" en general, sino una forma concreta que respeta lo que pandorx ya tiene bien y corrige sólo lo que le duele.

### La regla que decide el reparto

Un tipo vive en un paquete propio cuando **dos paquetes distintos lo necesitan**. Un tipo que sólo usa un caso de uso, vive con ese caso de uso.

Medido en el árbol actual:

| Tipo | Quién lo usa | Dónde va |
|---|---|---|
| `State`, `StateApproved`, `StateEscalated` | orchestration, project, chat, shared | `internal/state/` — paquete transversal, con nombre propio |
| `Lineage`, `StepRecord` | orchestration, chat, cmd | `internal/lineage/` — transversal |
| `Finding`, `Receipt` | orchestration | con el caso de uso que los produce (`report`, `seal_receipt`) |
| `Config`, `RoleAssignments`, `ModelCatalogEntry` | governance | con governance |
| `ChatSession`, `ChatMessage` | chat | con chat |
| `WorkLogEntry`, `ProjectState` | project | con project |

### El árbol recomendado

```text
internal/
  state/                     ← transversal: la máquina de estados
    state.go                 package state → State, StatePlanning, StateApproved…
  lineage/                   ← transversal: el linaje y sus registros
    lineage.go               package lineage → Lineage, StepRecord, Finding
    receipt.go
    store.go                 ← el port (Store, Sink), junto a quien lo usa
    bbolt/                   ← la implementación en bbolt
      lineage.go
  governance/                ← un contexto, varias features
    config/
      config.go              package config → Config, RoleAssignments
      service.go
      store.go               ← el port
      fs/                    ← la implementación en archivo
        store.go
    catalog/
      catalog.go             package catalog → ModelCatalogEntry
      service.go
      provider/              ← la fuente en vivo de los modelos
        provider.go
        minimax/             ← un subpaquete por proveedor
          catalog.go
          gemini/
          claude/
    capabilities/
      ...
  orchestration/
    run_flow/
      service.go             package runflow → el caso de uso
      types.go
      port.go                ← el port, junto al caso
      providers/             ← las implementaciones por tecnología
        claude/
        gemini/
        minimax/
        antigravity/
    report/
      service.go
      store.go               ← el port
      artifacts/             ← la implementación en disco
        store.go
    seal_receipt/
    show_lineage/
    apply_skills/
    verifier/
  project/
    worklog/
      service.go
      port.go
      bbolt/
    profile/
    wizard/
    inspect/
  agents/
    detect/
      service.go
      port.go
      host/                  ← la detección en el sistema
  chat/
    session/
      service.go
      port.go
      bbolt/
  workspace/
    initialize/
      service.go
      port.go
      fs/
```

### Las cuatro reglas que lo gobiernan

1. **El nombre del directorio es el nombre del paquete.** `manage_config/` con underscore y `package manage_config` se van; `config/` con `package config`. Es la regla de Go y elimina los **129 alias** de una vez, sin tocar un solo nombre de tipo.
2. **El port vive junto a quien lo usa**, en el mismo paquete que el caso de uso. `run_flow.port.go` sigue la regla que el ADR 0013 ya establece y que la comunidad repite.
3. **La implementación va en un subpaquete por tecnología**, sólo cuando hay más de una. Un subpaquete por proveedor cuando la familia crece (`providers/minimax/`, `providers/gemini/`); un archivo simple cuando no.
4. **Los tipos transversales van a un paquete transversal con nombre propio** (`state/`, `lineage/`), no a un `shared/` genérico. `shared/` es el nombre que más invita al vertido; `state/` dice exactamente qué contiene.

### Por qué esta forma y no las otras dos

**Contra "un directorio por feature, con `api/` y `service/` dentro":** funciona, pero paga un subpaquete por feature (`api/`, `service/`, `postgres/`, `handler/`) donde muchas features tienen una sola implementación. Pandorx tiene **14 casos de uso** y casi ninguno tiene dos adapters de la misma tecnología. Serían ~70 paquetes donde bastan ~45, y cada feature ganaría un nivel de indirección que no necesita.

**Contra "un solo paquete por feature, todo junto":** rompe la frontera de dependencias. `orchestration/adapters/bbolt.go` (38 archivos) y `orchestration/domain/lineage.go` acabarían en el mismo paquete, y entonces el dominio puede importar bbolt sin que nada lo impida. La separación por capas de Ben Johnson (`Packages as layers, not groups`) es lo que hoy impide eso, y funciona.

**A favor de la forma recomendada:** conserva la separación por capas *dentro* del paquete donde importa, y usa directorios para lo que Go sí usa directorios: la frontera de paquete.

### El cambio conceptual de fondo

Hoy la unidad es **la capa dentro del contexto**: `orchestration/domain/` tiene 10 archivos de cosas distintas, y `orchestration/application/` tiene 6 carpetas. El nombre del directorio dice el *rol* del código, no *qué hace*.

Después, la unidad es **la feature**: `orchestration/report/` contiene el caso, su port y su adapter. El directorio dice *qué hace*, y el rol del código se deduce del archivo.

Eso es exactamente lo que la comunidad Go recomienda: paquetes nombrados por lo que hacen, no por la capa.

## La secuencia de migración

Adoptar la estructura **por work units**, con un piloto que pruebe el patrón antes de migrar todo:

| WU | Alcance | Riesgo |
|---|---|---|
| W0 | Subir la cobertura de los paquetes que se van a tocar (`orchestration/adapters` está en 38.7 %) | item 3 |
| W1 | **Piloto**: migrar `project` (4 casos de uso, el contexto más pequeño con puerto real) + el ADR que lo describe | item 2 |
| W2 | Migrar `workspace`, `agents`, `chat` (1, 1 y 0 casos de uso respectivamente) | item 2 |
| W3 | Migrar `governance` (2 casos de uso, 41 archivos) | item 2 |
| W4 | Migrar `orchestration` (6 casos de uso, 142 archivos — el grande) | item 2 |
| W5 | Extraer `state/` y `lineage/` como paquetes transversales; verificar que nada se filtra | item 3 |
| W6 | Actualizar `AGENTS.md`, `README.md` y `arquetipos.md` | none |

**W1 es la prueba**: si `project` queda bien y los tests pasan sin excepciones, el patrón es sólido y W2-W5 son mecánicos. Si W1 exige excepciones, el patrón está mal y se para con un solo contexto tocado.

**W5 va al final a propósito**: mientras `state/` y `lineage/` sigan donde están, los contextos migrados siguen importándolos con su ruta vieja. Sacarlos al final significa que cada WU toca un contexto y deja el resto intacto — el diff de cada commit es revisable.

## Lo que queda sin verificar

- El **número exacto de paquetes** tras la migración (~45-55 es una estimación a partir del conteo actual de 44 y de los 14 casos de uso medidos, no un cálculo).
- Si **`internal/shared/platform/bbolt`** —que hoy no tiene ningún test— se reparte entre `lineage/bbolt/` y `project/adapters/bbolt/`, o si sobrevive como plataforma transversal. La regla propuesta dice que se reparte: los buckets de bbolt son de un dominio, no de una plataforma genérica. **Esto no está verificado** y es una decisión de W5.
- Si **`chat` sobrevive como contexto separado**. Hoy `chat` importa `orchestration/domain` (`internal/chat/application/service.go:9`) y usa `Lineage` en su API. Un contexto que depende de otro puede ser un cliente legítimo o una frontera mal puesta; no está claro cuál de las dos es.
- El impacto real en **tiempo de compilación**, que mejora con paquetes más chicos pero no está medido aquí.
