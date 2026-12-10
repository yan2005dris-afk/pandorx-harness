# Init — Contextualización Adaptativa del Proyecto

Proceso: **entender el negocio y el estado del repositorio antes de tomar decisiones
técnicas.** Es la precondición de la fase `plan`: sin contexto, el Orchestrator adivina al planificar.

Estado: **referencia.** Basado en **ADR 0009** y **ADR 0014**.

El protocolo de inicialización arquitectónica y contextualización (*Adaptive
Architecture Wizard*) ejecuta las 8 etapas que siguen.

Su propósito es evitar que el agente haga suposiciones a ciegas o proponga
tecnologías sobrediseñadas sin justificación.

---

## 1. El Principio Adaptativo: Derivar vs. Preguntar

Un repositorio **nunca debe forzar al usuario a responder lo que el código ya dice**:
1. **En proyectos existentes (*brownfield*):** El inspector de repositorio escanea el workspace y **deriva** con evidencia concreta (archivos, dependencias, configuraciones) las respuestas técnicas. El usuario solo confirma o ajusta con un clic.
2. **En proyectos nuevos (*greenfield*):** Se inicia la entrevista progresiva donde **cada fase depende lógicamente de la anterior**.
3. **La regla de oro:** El **alcance y propósito del negocio jamás se pueden adivinar por código**; esa fase siempre se dialoga con el usuario.

---

## 2. El Flujo Progresivo de las 8 Fases

Las 8 fases no son un cuestionario plano; constituyen un árbol de derivación donde la respuesta de una fase contextualiza y delimita las opciones de las siguientes:

```mermaid
flowchart TD
    F1["Fase 1: Naturaleza del Sistema y Dominio"] --> F2["Fase 2: Alcance y Límites de la Versión"]
    F2 --> F3["Fase 3: Concurrencia, Carga y Patrones de Ejecución"]
    F3 --> F4["Fase 4: Persistencia y Acceso a Datos"]
    F4 --> F5["Fase 5: Autenticación, Autorización y Seguridad"]
    F5 --> F6["Fase 6: Estrategia de Testing"]
    F6 --> F7["Fase 7: Despliegue e Infraestructura"]
    F7 --> F8["Fase 8: Observabilidad y Métricas"]
```

---

### Fase 1: Naturaleza del Sistema y Dominio
* **Propósito:** Comprender qué problema resuelve el software, quiénes son los consumidores y qué topología general corresponde.
* **Criterio de decisión:**
  - Identificar si la solución amerita una herramienta CLI, una librería/SDK, un backend para clientes web/móvil, o procesamiento de datos.
  - Priorizar la simplicidad arquitectónica: un **Monolito Modular** es la base preferida salvo que restricciones organizacionales o de despliegue independiente justifiquen una separación distribuida.

### Fase 2: Alcance y Límites de la Versión
* **Propósito:** Delimitar con exactitud las fronteras de la versión inicial o ciclo de desarrollo actual.
* **Criterio de decisión:**
  - Especificar los casos de uso críticos indispensables.
  - Explicitar qué requerimientos quedan deliberadamente fuera de alcance para evitar complejidad accidental y *scope creep*.

### Fase 3: Concurrencia, Carga y Patrones de Ejecución
* **Propósito:** Determinar el modelo de ejecución y la necesidad de procesamiento asíncrono.
* **Criterio de decisión:**
  - Identificar si el flujo es puramente síncrono (request-response).
  - Determinar si existen tareas en segundo plano o desacoplamiento entre módulos que justifiquen patrones asíncronos locales o ligeros (ej: colas en memoria, Pub/Sub interno, Outbox Pattern, workers locales o brokers dedicados).

### Fase 4: Persistencia y Acceso a Datos (Derivación en Cascada)
* **Propósito:** Elegir el modelo de datos y la abstracción de acceso adecuada según las necesidades del dominio.
* **Criterio de decisión:**
  - **Paso 4.1 — Modelo de Almacenamiento:** Determinar si los datos son altamente estructurados y relacionales (RDBMS: PostgreSQL, MySQL, SQLite), orientados a documentos/series temporales (NoSQL) o si el servicio es sin estado (*stateless*).
  - **Paso 4.2 — Estrategia de Acceso:** Según el lenguaje acordado, elegir entre tipado estricto/consultas compiladas (ej: `sqlc`, jOOQ), ORM declarativo (ej: Prisma, TypeORM, Hibernate) o adaptadores ligeros/drivers directos.

### Fase 5: Autenticación, Autorización y Seguridad
* **Propósito:** Establecer el modelo de confianza y protección de datos.
* **Criterio de decisión:**
  - Determinar si el sistema es de acceso público, interno de red o requiere identidad.
  - Definir el esquema de sesión (tokens de acceso stateless, sesiones gestionadas, OAuth2/OIDC).
  - Establecer el modelo de autorización: control de acceso por roles (RBAC), atributos (ABAC) o aislamiento multi-tenant.

### Fase 6: Estrategia de Testing y Calidad
* **Propósito:** Fijar la disciplina de pruebas requerida para los agentes.
* **Criterio de decisión:**
  - Definir las herramientas oficiales de testing unitario y aislamiento para el rol Implementador (`Apply`).
  - Establecer los criterios y entornos de integración y pruebas E2E que auditará el rol Revisor (`Reviewer`).

### Fase 7: Despliegue e Infraestructura Local
* **Propósito:** Estandarizar el entorno de desarrollo y la forma de empaquetar la aplicación.
* **Criterio de decisión:**
  - Definir dependencias locales (Docker Compose, Podman Quadlet, bases de datos embebidas).
  - Especificar contratos de configuración y variables de entorno (`.env.example`).
  - Configurar flujos de validación automática (CI local o remoto).

### Fase 8: Observabilidad y Diagnóstico
* **Propósito:** Definir cómo se inspecciona el comportamiento de la aplicación en ejecución.
* **Criterio de decisión:**
  - Establecer el estándar de bitácoras (logs estructurados en formato JSON / stdout).
  - Determinar la necesidad de recolección de métricas, reporte de excepciones y trazabilidad distribuida.

---

## 3. Artefactos Producidos por `/init`

Al resolver las 8 etapas (derivadas por el inspector o acordadas con el operador), se
consolidan **dos niveles de documentación**:

```text
raiz-del-proyecto/
├── AGENTS.md                    # Nivel 1: reglas e invariantes ultra-compactas
└── pdd/
    ├── context/
    │   └── project-context.md   # Nivel 2: las 8 etapas con su proveniencia
    ├── tasks/                   # specs de las features (fase plan)
    └── <work-item>/             # plan.md · apply.md · review.md
```

1. **`AGENTS.md` (raíz):**
   - Propósito del sistema y topología acordada.
   - Stack, motor de persistencia y convenciones no negociables.
   - Comandos canónicos de build, test, lint y formato.
   - *Objetivo:* cero desperdicio de tokens en las llamadas habituales.
2. **`pdd/context/project-context.md`:**
   - Las respuestas de las 8 etapas con su **proveniencia** (`user`, `derived`,
     `confirmed`).
   - Justificación de los compromisos arquitectónicos y la evidencia que los soporta.
   - *Objetivo:* memoria técnica viva que el Orchestrator consulta para validar
     dependencias y restricciones.

---

## 4. Precondición obligatoria de `plan`

> [!IMPORTANT]
> La fase `plan` requiere el contexto técnico y de negocio consolidado en
> `AGENTS.md` y `pdd/context/project-context.md`. Si se invoca sobre un proyecto sin
> contexto, el orquestador redirige a completar `/init`.
