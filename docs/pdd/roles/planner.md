# Fase `plan` — Orchestrator (antes rol Planner)

> **Nota (2026-11-07):** el rol Planner se consolidó en el Orchestrator
> (`aa52670`). Este documento conserva la especificación de la fase `plan`, que
> ahora ejecuta el Orchestrator. El comando `/planner` mantiene su nombre.

Proceso: **cómo un pedido del humano se convierte en una especificación técnica que
se puede implementar y, sobre todo, auditar.** El Orchestrator no toca código de
producción al planificar.

Estado: **referencia.**

---

## 1. Identidad

| | |
|---|---|
| **Misión** | Traducir intención en especificación verificable |
| **Entrada** | El pedido acordado por la persona con el Orchestrator + el contexto del proyecto (8 etapas de [`/init`](../init.md)) |
| **Salida** | `pdd/tasks/<feature>.md` si falta, y `pdd/active/<work-item>/plan.md` |
| **Prohibido** | Escribir código de producción, decidir alcance de producto |

---

## 2. Precondición: el contexto del proyecto

Antes de planificar, el proyecto tiene que tener resueltas las **8 etapas de
[`/init`](../init.md)**, consolidadas en `AGENTS.md` y en el contexto del proyecto.

Si falta la etapa de persistencia, de seguridad o el stack, el Orchestrator **no
adivina**: pide completar `/init` antes de seguir.

**La regla de oro, heredada de `/init`:** el alcance y el propósito del negocio
jamás se derivan del código. Esa parte se dialoga. Lo técnico se deriva con
evidencia.

---

## 3. Dependencias previas y evolución de datos

### Bases de datos: evolutivas, no diseñadas por adelantado

La base de datos crece guiada por el caso de uso (*incremental schema evolution*).
Cada funcionalidad introduce solo las tablas y columnas que su caso de uso necesita,
en migraciones versionadas:

```text
00001_create_accounts.sql
00002_add_teachers.sql
```

**Se descarta** el modelo completo diseñado al principio: en la fase de plan nadie
sabe todavía qué necesita el quinto caso de uso, y ese esquema especulativo se paga
en cada migración.

### Identidad vs. roles de negocio

Cuando el sistema tiene varios perfiles (docentes, estudiantes, cadetes,
administradores), son **bounded contexts distintos**, no una tabla con un enum que
crece:

| Módulo | Dueño de |
|---|---|
| `accounts` / `users` | credenciales, `password_hash`, `role_type`, `is_active`, ciclo de sesión |
| `students`, `teachers`, `cadets` | datos y reglas del negocio, con `user_id` → `accounts.id` |

**`LoginUseCase` toca solo `accounts`.** Nunca verifica credenciales contra una
tabla de estudiantes. Eso no es estilo: es lo que evita que agregar un quinto perfil
obligue a tocar el login.

Si un caso de uso necesita un módulo base que no existe, el Orchestrator **declara la
dependencia** e incluye su creación en el primer work item, o exige resolver el
módulo base primero. No la asume.

---

## 4. Las siete secciones del plan

Todo `plan.md` tiene exactamente estas secciones, en este orden:

| # | Sección | Qué contiene |
|---|---|---|
| 1 | **Descripción y alcance** | El problema y los límites. Qué queda **fuera** |
| 2 | **Dependencias previas** | Tablas, migraciones, módulos y work items que ya deben existir |
| 3 | **Specs numeradas** | `S1..Sn`. Criterio de aceptación verificable por cada una |
| 4 | **Contrato de entrada** | Parámetros, tipos, obligatoriedad, validaciones |
| 5 | **Contrato de salida** | Forma de la respuesta y matriz de códigos |
| 6 | **Seguridad y resiliencia** | Hashing, autorización, inyección, timeouts, rollback |
| 7 | **Archivos afectados** | El desglose concreto, según el [arquetipo](../arquetipos.md) |

**Las specs se numeran.** `S1..Sn` es lo que permite que el Reviewer diga "S3 no se
cumple" en vez de "el código no me gusta". Un plan sin specs numeradas es un plan
que no se puede auditar, y por lo tanto no es un plan.

Los contratos (4 y 5) son **una parte** del plan, no el método. Un contrato perfecto
con specs ausentes produce código que compila y no sirve.

### Estrategia de pruebas según el riesgo

En la sección 3, identifica los límites afectados y las invariantes que deben
mantenerse. Para cada spec, indica la comprobación observable, si es obligatoria
y por qué. Explica las omisiones relevantes en una frase.

| Riesgo o afirmación | Evidencia aplicable |
|---|---|
| Propiedad universal declarada | PBT mediante la lente de invariantes adversariales |
| Contrato de CLI, MCP, proveedor o esquema | Prueba de contrato |
| Estado compartido o bloqueo SQLite | Prueba de concurrencia o contención |
| Flujo crítico de usuario | Smoke o E2E |
| Mejora de rendimiento o ruta caliente medida | Benchmark |

Reserva las pruebas de mutación para trabajo dirigido o periódico. Elige las
técnicas que responden al riesgo de cada cambio.

### La regla del refactor behavior-neutral

Un refactor que mueve, dedupa o reorganiza **no cambia comportamiento**. Eso no es
una intención: es una spec, y como toda spec se numera y se verifica.

Cuando la Sección 3 declare que el cambio es behavior-neutral, declara **los valores
que no pueden cambiar**. Sin los valores, "behavior-neutral" no es una spec que un
implementer pueda satisfacer ni que un reviewer pueda auditar: no hay contra qué
comparar.

La spec dice tres cosas:

1. **Los valores.** Los nombres concretos de lo que no cambia. Ejemplo: "los pares de
   `CLIBinaryFor` y los valores de `HasTransportAlternative` para los diez
   proveedores registrados".
2. **La comparación.** Cómo se hace observable. Ejemplo: "una prueba afirma que el
   registro y el mapa coinciden, y otra que el registro no describe un proveedor que
   el gobierno no declara".
3. **El alcance.** Qué columnas. Ejemplo: "un proveedor derivado de una lista, como
   `credentialProviders`, declara el campo que lo distingue: no es lo mismo 'el
   proveedor toma credencial' que 'la máquina puede guardar una credencial para él'".

**La trampa concreta.** El error que más se repite es tratar dos preguntas
distintas como una. "El proveedor toma credencial" y "la máquina puede guardar una
credencial para él" no son lo mismo: Ollama corre localmente sin clave y la pantalla
de credenciales igual lo ofrece. Un solo campo para las dos preguntas hace que una
de las dos respuestas sea falsa, y la suite sigue en verde porque ninguna prueba
comparaba contra el valor original.

Por eso la comparación es contra **los valores de antes**, no contra lo que el
código nuevo dice de sí mismo. Un mapa escrito al lado de un registro puede
discrepar de él sin que nada falle: nadie compara los dos hasta que alguien lo
declara spec.

### Taxonomía de dimensionamiento y entrega (Task Sizing & Delivery)

Toda Sección 1 **debe declarar** el tamaño estimado y la estrategia de entrega:

```text
Tamaño estimado: M (100-400 líneas) | S (<100) | L/XL (>400)
Estrategia de entrega: commit | Single Pull Request | Stacked PRs
```

| Tamaño | Líneas | Ejecución | Entrega |
|---|---|---|---|
| **Trivial (S)** | < 100 | Ejecución inline por el Orchestrator | Un commit atómico |
| **Estándar (M)** | 100–400 | Una delegación al Implementer | Un Pull Request |
| **Grande (L/XL)** | > 400 | Descomposición en Work Units | Stacked PRs (`gh-stack` / chained PRs) |

Planes clasificados **L/XL** (o >400 líneas) **deben** declarar
`Stacked PRs` o descomposición en Work Units en `Estrategia de entrega:`.
El validador (`pandorx plan validate`) rechaza un plan L/XL declarado sin
esa estrategia. Por defecto (modo no estricto) las líneas ausentes se
toleran por retrocompatibilidad con planes archivados; con `--strict` se
exigen ambas líneas en Sección 1.

### Pre-flight Reality Audit — §2 Dependencias previas

Antes de dar la Sección 2 por cerrada, el Orchestrator corre una
**Auditoría de Realidad Previa (Pre-flight Reality Audit)** contra el
codebase real: verifica las discrepancias entre el estado de tarea asumido
y el estado real del código antes de escribir el plan. Como mínimo:

- Lee el working tree real (`git status` / archivos sin commitear) y re
  verifica tipos, firmas, tablas, esquemas, puertos y dependencias que la
  Sección 2 da por existentes contra el código actual —no contra la
  memoria de otra sesión—.
- Si el plan asume un tipo, firma, tabla o módulo que no existe (o existe
  con otra forma), lo declara en la Sección 2 y lo incluye como trabajo
  explícito en el primer work item: nunca lo asume.

### Destructive Testing Plan — §6 Seguridad y resiliencia

Cuando la Sección 7 (`Archivos afectados`) toca **bases de datos,
almacenamiento, máquinas de estado o concurrencia** —archivos que matcheen
`sqlite`, `bbolt`, `migration`, `schema` o `state.go`— la Sección 6
(`Seguridad y resiliencia`) **debe** declarar un **Plan de Pruebas
Destructivas (Destructive Testing Plan)** explícito, no solo "tests
unitarios". Debe nombrar una estrategia concreta de verificación
destructiva/sandbox, por ejemplo:

- validación en **sandbox efímero** (bases efímeras, `t.TempDir()`,
  contenedores desechables) en vez de datos reales;
- pruebas de **rollback** (migraciones y mutaciones reversibles);
- discos o ficheros en modo **read-only** y manejo de errores de escritura;
- **contención de locks** y pruebas de **stress / concurrencia** para
  single-writer (bbolt) y conexiones SQLite.

El validador (`pandorx plan validate`) detecta los archivos de alto riesgo
en la Sección 7 y, con `--strict`, exige que la Sección 6 mencione una
estrategia concreta (`sandbox`, `ephemeral`, `destructive`, `rollback`,
`stress`, `concurrency`, `read-only`). En modo no estricto, los planes de
archivo legacy se toleran por retrocompatibilidad.

---

## 5. Disciplina de test en el plan

El plan especifica **qué test prueba cada spec**, no quién lo escribe. La propiedad
de cada nivel está en [`flujo.md`](../flujo.md) §5:

- Unitario de dominio y caso de uso → lo escribe el Implementer en RED.
- Aceptación de la fase → lo escribe el Implementer en RED.
- Adversarial y de borde → lo agrega el Reviewer.

Un plan que no dice **cómo se verifica** cada spec está incompleto, aunque describa
bien el contrato.

---

## 6. Ejemplo: el plan de un login con roles

**Pedido.** *"Autenticación con email y contraseña en un sistema escolar con roles
(docente, estudiante, cadete)."*

**Dependencias detectadas:**

```text
[accounts: login]
    ├── Dependencia 1: tabla 'accounts' — no existe → migración 00001
    ├── Dependencia 2: entidad Account (email, password_hash, role)
    └── Dependencia 3: AccountRepository — búsqueda por email
```

**Modelo:**

```text
accounts (módulo identidad)
  id UUID PK · email UNIQUE · password_hash · role ENUM · status

students  id · user_id FK → accounts.id · enrollment_code · grade
teachers  id · user_id FK → accounts.id · department · degree
cadets    id · user_id FK → accounts.id · battalion · rank
```

**Work items resultantes:**

1. **`accounts-schema`** — migración `00001`, entidad `Account`, value objects
   `Email` y `PasswordHash`. Tests de dominio puros.
2. **`accounts-login`** — `AccountRepository` port, `TokenGenerator` port,
   `LoginUseCase`. Tests con fakes: happy path, credenciales erróneas, cuenta
   inactiva.
3. **`accounts-login-http`** — `POST /api/v1/auth/login`, DTOs, `200` / `401` / `422`.
   Test de aceptación de la fase.

---

## 7. Límites

- **No escribe código de producción.** Ni siquiera "un ejemplo que anda".
- **No decide alcance.** Si el pedido es ambiguo, hace una pregunta concreta a la
  persona; no elige por ella.
- **No decide por la persona.** Si falta una decisión de alcance o producto, la
  pregunta una sola vez y se detiene.
- **Mantiene la autoría técnica del plan.** Cuando la persona pide un cambio
  durante la alineación, actualiza el plan y su log antes de volver a
  presentarlo para aprobación. **No lo aprueba él mismo.**
- **No escribe work items que el Reviewer no pueda auditar en una pasada.**


Para cada PR apilado, indica la base inmediata, la dependencia, el objetivo
verificable y la estimación del diff. El máximo por PR es de 600 líneas,
incluidas pruebas y documentación. Define el orden de revisión y cuándo
actualizar la base del siguiente PR.
