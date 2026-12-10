# Arquetipos y Patrones Arquitectónicos

Proceso: **cómo estructurar carpetas según el sistema de tipos del lenguaje, para
que el Orchestrator proponga un desglose de archivos que el Implementer pueda seguir sin
inventar.** Aplica **Screaming Architecture** y **Hexagonal Architecture (Ports &
Adapters)**.

Estado: **referencia.** Es una guía de selección, no un dogma: la estructura de un
proyecto existente gana sobre el patrón teórico (§3).

---

## 1. Patrón A — Composición e interfaces de consumidor
> **Aplica a:** Go, Rust, Zig y lenguajes no basados en jerarquías de clases.

### Principios de diseño:
* **Sin jerarquías de clases:** Modelado mediante estructuras de datos (`structs`), constructores explícitos y composición.
* **Paquetes planos por Bounded Context:** Se evitan subcarpetas artificiales (`domain/`, `application/`) para prevenir ciclos de importación (`import cycle not allowed`) y nombres redundantes (*stuttering*).
* **Interfaces definidas por el consumidor:** El puerto de salida se declara en el paquete del caso de uso con la superficie mínima requerida, no en un paquete compartido de interfaces.
* **DTOs pragmáticos:** El contrato de transporte y los parámetros de operación conviven en el paquete del módulo sin capas intermedias innecesarias de mapeo.

### Estructura de carpetas:

```text
internal/ (o src/)
└── <modulo>/
    └── <submodulo>/
        │   # --- DOMINIO ---
        ├── <entity>.go                   # Structs de dominio, invariantes y validaciones puras
        ├── errors.go                     # Errores centinela de negocio
        │
        │   # --- PUERTOS (Salida) ---
        ├── repository.go                 # Interface requerida por el caso de uso
        │
        │   # --- APLICACIÓN / CASOS DE USO ---
        ├── dto.go                        # Structs de entrada/salida y parámetros de operación
        ├── <submodulo>_service.go        # Lógica de aplicación: orquesta dominio y puertos
        │
        │   # --- ADAPTADOR PRIMARIO (Entrada / Conducción) ---
        ├── <submodulo>_handler.go        # Adaptador HTTP/gRPC/CLI: parsea y llama al Service
        │
        │   # --- ADAPTADOR SECUNDARIO (Infraestructura / Conducido) ---
        └── <storage_driver>/             # postgres/, mongodb/, etc.
            ├── <submodulo>_repository.go # Implementación de la interface
            └── mapper.go                 # Conversión entre tipos de persistencia y dominio
```

---

## 2. Patrón B — OOP y contratos explícitos
> **Aplica a:** TypeScript, Java, C#, Kotlin y lenguajes orientados a objetos con tipado nominal/estructural e inyección de dependencias.

### Principios de diseño:
* **4 Capas Físicas Explícitas:** Separación física estricta entre Dominio, Aplicación, Interfaces (Adaptadores Primarios) e Infraestructura (Adaptadores Secundarios).
* **Desacoplamiento Request DTO vs. Command DTO:**
  * **Request DTO (`interfaces/`):** Contrato con el exterior (anotaciones de validación web, decoradores de Swagger, parseo JSON).
  * **Command DTO (`application/`):** Contrato interno puro del caso de uso (sin dependencias web; apto para ser invocado por REST, GraphQL, workers de colas o CLI).
* **Mapeo y Pragmatismo:**
  * En operaciones complejas o de escritura, se separan los contratos usando mapeo explícito en el controlador o métodos de fábrica en la entidad.
  * En lecturas simples (queries/GETs), se recomienda proyectar directamente desde la base de datos al DTO de salida sin crear mappers ni entidades intermedias innecesarias.

### Estructura de carpetas:

```text
src/
└── <modulo>/
    └── <submodulo>/
        │   # --- 1. DOMINIO (Core puro, sin dependencias de frameworks) ---
        ├── domain/
        │   ├── entities/
        │   │   └── <entity>.entity.ts            # Entidades ricas con métodos de negocio
        │   ├── value-objects/
        │   │   └── <value-object>.vo.ts          # Tipos inmutables con validación propia
        │   ├── exceptions/
        │   │   └── <business>.exception.ts       # Excepciones de negocio tipadas
        │   └── ports/                            # Interfaces abstractas de salida
        │       ├── <entity>-repository.port.ts
        │       └── <service>-client.port.ts
        │
        │   # --- 2. APLICACIÓN (Casos de uso / Orquestación) ---
        ├── application/
        │   ├── commands/                         # O dtos/: Datos que el caso de uso necesita
        │   │   ├── <action>-<entity>.command.ts
        │   │   └── <entity>-result.dto.ts
        │   └── use-cases/
        │       ├── <action>-<entity>.use-case.ts # Clases de caso de uso (un execute por acción)
        │       └── find-<entity>.use-case.ts
        │
        │   # --- 3. INTERFACES (Adaptadores de Entrada / Driving) ---
        ├── interfaces/
        │   ├── http/
        │   │   ├── requests/
        │   │   │   └── <action>-<entity>.request.ts # Validaciones HTTP (class-validator, Zod, Jakarta)
        │   │   ├── responses/
        │   │   │   └── <entity>.response.ts         # Serialización de respuesta
        │   │   ├── mappers/                         # Opcional: solo si requiere transformación no trivial
        │   │   │   └── <entity>-http.mapper.ts
        │   │   └── controllers/
        │   │       └── <submodulo>.controller.ts    # Maneja la petición y delega al UseCase
        │   └── consumers/                           # Listeners de eventos o colas (Kafka, RabbitMQ)
        │
        │   # --- 4. INFRAESTRUCTURA (Adaptadores de Salida / Driven) ---
        ├── infrastructure/
        │   ├── persistence/
        │   │   ├── <driver>-<entity>.repository.ts  # Implementa el puerto del dominio
        │   │   └── mappers/                         # Opcional: traduce Model ORM <-> Entidad Dominio
        │   │       └── <entity>-persistence.mapper.ts
        │   └── external/                            # Clientes HTTP externos, correos, storage
        │
        └── <submodulo>.module.ts (o Config.java)     # Ensamblado del módulo / Inyección de dependencias
```

---

## 3. La estructura existente gana

**Regla, antes que cualquiera de los dos patrones:** en un proyecto que ya tiene una
estructura, el arquetipo **no la reemplaza**. El Orchestrator propone archivos dentro de
la organización que el proyecto ya usa; migrar de arquetipo es una decisión propia,
con su plan y su work item, nunca un efecto colateral de implementar una feature.

### Caso concreto: este repositorio

`pandorx` es Go, pero **no** sigue el Patrón A. Su estructura es la del Patrón B:

```text
internal/<contexto>/
├── domain/          # tipos puros, sin I/O
├── application/     # casos de uso + ports
└── adapters/        # implementaciones concretas
```

Declarado en el `AGENTS.md` del repo y verificado en `internal/` (siete contextos:
`agents`, `chat`, `governance`, `orchestration`, `project`, `shared`, `workspace`).

**Por qué el Patrón A no aplica acá.** La regla de "paquetes planos para evitar
`import cycle`" es correcta cuando el proyecto se diseña desde cero. En `pandorx`,
la separación por capa es lo que permite que `adapters/artifacts` dependa del port de
`application/report` sin que `application` conozca al adaptador — y eso se pierde si
las capas se aplanan.

**Lo que sí se hereda del Patrón A:** los puertos se declaran **en el paquete del
caso de uso** que los consume (`.port.go` al lado del `.service.go`), no en un
paquete compartido de interfaces. Es el principio que evita el ciclo, y ese sí aplica
a cualquier estructura.

Un agente que lea este documento no debe concluir "Go ⇒ paquetes planos". Debe
concluir: **mirá la estructura que ya existe, y seguí esa.**

---

## 4. Matriz de selección

| Criterio | Patrón A (Composición / Paquetes Planos) | Patrón B (OOP / 4 Capas Explícitas) |
| :--- | :--- | :--- |
| **Familias de lenguaje** | Go, Rust, Zig, C | TypeScript, Java, C#, Kotlin |
| **Mecanismo de abstracción** | Structs, Interfaces implícitas, Funciones | Clases, Interfaces formales, Polimorfismo nominal |
| **Gestión de DTOs** | Unificado / pragmático en el paquete (`dto.go`) | Separado según necesidad: Request DTO vs. Command DTO |
| **Estrategia de carpetas** | Cohesión por submódulo sin capas profundas | 4 capas físicas (`domain`, `application`, `interfaces`, `infrastructure`) |
| **Razón principal** | Evitar `import cycle` y respetar la idiomaticidad del lenguaje | Proteger el dominio de frameworks y facilitar inyección por contenedor |
