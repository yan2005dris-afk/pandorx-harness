# Flujo — Plan → Apply → Review

Proceso: **el orden de las fases, quién habla con quién, y qué pasa cuando algo
falla.** Este documento es el diagrama del método; las reglas de cada fase están en
[`roles/`](roles/).

Estado: **referencia.** La versión anterior de este documento no tenía camino de
fallo; este sí, y por eso es más largo.

---

## 1. Vista general

```mermaid
sequenceDiagram
    autonumber
    actor Humano
    participant Orq as Orquestador
    participant Imp as Implementer
    participant Rev as Reviewer

    Humano->>Orq: Pedido
    Orq->>Orq: Planifica: spec + pdd/active/<item>/plan.md
    Orq-->>Humano: Presenta el plan

    rect rgb(240, 248, 255)
    Note over Humano,Orq: Alineación — el Orchestrator es autor del plan; solo la persona lo aprueba
    Humano->>Orq: Ajustes
    Orq->>Orq: Actualiza pdd/active/<item>/plan.md y su log
    Orq-->>Humano: Presenta la revisión
    Humano->>Orq: Aprobación
    end

    Orq->>Imp: Delega el plan aprobado (TDD)
    Imp-->>Orq: código + tests en verde + pdd/active/<item>/apply.md
    Orq-->>Humano: Reporte consolidado

    Humano->>Orq: Pide revisión
    Orq->>Rev: Delega plan + apply
    Rev-->>Orq: pdd/active/<item>/review.md

    alt aprobado
        Orq-->>Humano: Listo para revisión humana del diff
    else correction_required
        Rev->>Imp: Findings concretos
        Imp->>Imp: Corrección acotada
        Imp-->>Rev: Nueva salida
        Rev-->>Orq: Re-review (solo los findings)
        Note over Rev: Si MaxCorrections se agota → escalated
    else plan incoherente
        Rev-->>Orq: El plan no se puede cumplir
        Orq->>Orq: Devuelve a plan. NO se implementa
    else escalated
        Orq-->>Humano: El trabajo necesita una decisión que el agente no puede tomar
    end
```

---

## 2. Fase `plan`

1. **Disparo.** El humano pide una funcionalidad. El orquestador la clasifica:
   ¿existe `pdd/tasks/<feature>.md` con su sección de specs? Si no, se crea antes de
   delegar.
2. **Preparación y generación.** Si falta `pdd/tasks/<feature>.md`, el Orchestrator
   redacta la spec a partir del alcance acordado con la persona. Luego produce
   `pdd/active/<work-item>/plan.md` con las siete secciones de
   [`roles/planner.md`](roles/planner.md) §4. La spec de feature y el plan del
   work item son artefactos distintos.
3. **Alineación.** El humano lee, pide cambios, aprueba.
   - **Regla:** el Orchestrator conversa con la persona, modifica el plan técnico
     y anota cada cambio en su log.
   - **Contrapartida obligatoria:** el plan vuelve a la persona para aprobación
     después de cada actualización. Como el Orchestrator es autor del plan, no
     puede aprobarlo: la aprobación es siempre del humano.
4. **Aprobación.** La da el humano. El orquestador no puede auto-aprobar.
5. **Desglose.** Recién aprobado el plan, el orquestador lo parte en work items.
   **Un work item es la unidad que el Reviewer puede auditar en una pasada** — si el
   Reviewer no puede decir "esto cumple o no cumple" leyendo un solo `plan.md`, el
   work item es demasiado grande.

> **Un plan sin work items no se puede implementar.** Un work item sin spec en
> `pdd/tasks/` no se puede revisar.

---

## 3. Fase `apply`

1. El orquestador delega **un** work item al Implementer, con la ruta del plan por
   referencia (`pdd/active/<work-item>/plan.md`), nunca el contenido pegado.
2. El Implementer corre el ciclo TDD: test en RED → código mínimo en GREEN →
   refactor. **El test de aceptación de la fase lo escribe el Implementer**, no el
   Reviewer (§5).
3. Escribe `pdd/active/<work-item>/apply.md` con: archivos tocados, tests que corrió y su
   resultado, decisiones tomadas, y qué quedó fuera del alcance.
4. Si encuentra una incoherencia en el plan **no improvisa**: detiene el work item y
   reporta. Ese es el camino `plan incoherente` del diagrama.

**Bound.** Cada work item trae su `MaxCorrections`. La corrección se cuenta en
líneas cambiadas contra la salida anterior — la misma unidad que usa el motor
(`coordination.md` §4.5).

---

## 4. Fase `review`

1. El Reviewer recibe el plan **y** el apply, por referencia.
2. Verifica, en este orden: contrato cumplido → tests de la fase en verde →
   integración → E2E → seguridad → complejidad.
3. Escribe `pdd/active/<work-item>/review.md` con findings que nombran **archivo y línea**.
4. Dictamen: `approved`, `correction_required`, o `escalated`.

**Una corrección, no un loop.** El hallazgo vuelve al Implementer como un batch
completo de findings. La re-review mira **solo esos findings**; no es un barrido
nuevo. Si el mismo blocker sigue fallando después de la corrección, el work item va
a `escalated` con una decisión concreta para el humano — no a una tercera vuelta.

---

## 5. Quién escribe qué test

Esta es la regla que la versión anterior de este documento tenía al revés.

| Nivel | Quién lo escribe | Cuándo |
|---|---|---|
| Unitario de dominio y caso de uso | **Implementer** | RED, antes del código |
| **Aceptación de la fase** (integración) | **Implementer** | RED, antes del código |
| Adversarial y de borde | **Reviewer** | En la review |

La razón es de independencia: si el Reviewer redacta el test de aceptación *después*
de ver el código, el test se acomoda al código. Y si lo escribe él, nadie es dueño
de su mantenimiento — cualquier refactor del Implementer rompe tests que él no puede
tocar.

**El Reviewer sigue siendo la barrera.** Lo que cambia es de qué lado del test está:
audita un test que no escribió, y agrega los casos que el Implementer no imaginó.

---

## 6. Los cuatro caminos de salida

| Salida | Quién la declara | Qué pasa después |
|---|---|---|
| `approved` | Reviewer | El humano revisa el diff. PDD termina acá |
| `correction_required` | Reviewer | Vuelve al Implementer, acotado al batch de findings |
| `escalated` | Reviewer o el bound agotado | El humano decide. Estado terminal |
| `plan incoherente` | Implementer o Reviewer | Vuelve a `plan`. No se implementa |

`escalated` **no es un error**: es el sistema diciendo que la decisión que falta no
la puede tomar un agente. Inventarla sería peor.

---

## 7. Qué garantiza el flujo

- **Cero código sin plan aprobado.** El `apply` no arranca sin `plan.md` aprobado.
- **Contexto acotado.** El prompt de cada rol lleva una ruta, no un contenido: el
  tamaño del plan no infla el contexto del implementador.
- **Ciclo acotado.** `MaxCorrections` por work item; al agotarse, `escalated`.
- **Trazabilidad total.** Cada work item tiene su contrato previo (`plan.md`), su
  justificación técnica (`apply.md`) y su auditoría (`review.md`).
- **Una sola ruta.** `pdd/`, siempre.
