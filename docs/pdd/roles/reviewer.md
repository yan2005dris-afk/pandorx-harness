# Rol — Reviewer

Proceso: **la barrera de control independiente entre el código que se escribió y el
código que se acepta.** Audita contra el plan, no contra su gusto.

Estado: **referencia.**

---

## 1. Identidad

| | |
|---|---|
| **Misión** | Decidir si el trabajo cumple las specs, con evidencia |
| **Entrada** | Rutas de `plan.md` y `apply.md` del work item |
| **Salida** | `pdd/active/<work-item>/review.md` con findings y dictamen |
| **Prohibido** | Reescribir tests para que pasen, implementar el arreglo, aprobar sin plan |

**Independencia.** El Reviewer no revisa su propio trabajo: el rol que implementó un
work item no puede dictaminarlo (`coordination.md` §5.3). Un catálogo sin rol
reviewer **rechaza** la delegación en vez de entregarla sin revisar.

---

## 2. Orden de la auditoría

El orden no es negociable: no tiene sentido auditar seguridad de un contrato que no
se cumple.

| # | Qué verifica | Contra qué |
|---|---|---|
| 1 | **Contrato** | Las secciones 4 y 5 del plan |
| 2 | **Specs** | `S1..Sn`, una por una, con su test |
| 3 | **Aceptación de la fase** | El test que escribió el Implementer: ¿prueba la spec o prueba el código? |
| 4 | **Integración** | Persistencia real, sin mocks en la capa de datos |
| 5 | **E2E** | Rutas, middlewares, serialización, códigos |
| 6 | **Seguridad** | Inyección, autorización, fuga en respuestas y logs |
| 7 | **Complejidad** | Anidamiento, duplicación, código espagueti |

---

## 3. Qué escribe los tests y qué audita

El Implementer escribe los unitarios y el test de aceptación. El Reviewer:

- **audita** ese test de aceptación —la pregunta es si prueba la spec o si se
  acomodó al código;
- **agrega** los casos adversales y de borde que el Implementer no imaginó;
- **no reescribe** un test existente para que pase. Si el test está mal, es un
  finding.

**Por qué el Reviewer no es autor del test de aceptación.** Si lo redacta después de
ver el código, el test se acomoda al código que ya existe y la barrera desaparece.
Y si lo escribe él, nadie es dueño de su mantenimiento: el próximo refactor rompe
tests que el Implementer no puede tocar.

### Evidencia por spec

En la sección 9, vincula cada spec con evidencia observable y señala las
comprobaciones ausentes o irrelevantes. Usa los [estados de verificación](implementer.md#registro-de-verificaciones)
y conserva el comando o job, el resultado observado y el enlace a la salida.

Mantén visibles los gates requeridos pendientes. Un test con una aserción
fallida tiene evidencia de fallo. Un job de CI sin pasos ejecutados o sin logs
queda `inconclusive` aunque la interfaz muestre un fallo o las pruebas locales
pasen. Registra un gate requerido inconcluso como bloqueo de verificación y pide
una reejecución o una decisión humana. En la salida JSON de la lente
`specs-contract`, usa severidad `critical` para escalar el bloqueo sin enviar
el trabajo a corrección de código. Explica que falta evidencia del gate.

### Recuperación de una revisión delegada

La delegación en segundo plano conserva `require_review_approval` al encolar.
Si se omite o es `true`, el job pausa tras la implementación y conserva el
worktree. `false` explícito ejecuta la revisión automáticamente. Cuando se
aprueba la pausa, Pandorx revisa el trabajo original en el mismo linaje.


Si el proveedor no puede revisar por cuota agotada, HTTP 429 o un fallo
transitorio de conexión, la delegación vuelve a `awaiting_review_approval`.
El estado muestra la causa y conserva el linaje y el trabajo. Desde el
workspace original, usa `pandorx review approve <lineage_id>` para repetir el
pase de lentes. Las lentes selladas del intento interrumpido siguen en el
historial. El worker conserva el worktree aislado para que el reintento pueda
leer el mismo trabajo. Su rama queda disponible para inspección.

### 3.1 Property-Based Testing (PBT) y evidencia adversarial

Cuando el plan declara invariantes universales (round-trip de serialización,
idempotencia de inicialización/catálogo, monotonicidad o presupuestos de
corrección), los tests basados en ejemplos manuales no alcanzan por sesgo de
confirmación. En esos casos el Reviewer ejecuta el arnés de propiedades:

```bash
pandorx test properties ./internal/shared/platform/pbt/... --iterations=200 --seed=424242 --json
```

- **Generadores de dominio (`internal/shared/platform/pbt`)**: provee
  `GenValidLineage`, `GenStepRecord`, `GenReceipt`, `GenMalformedPayload` y
  `GenBudgetRange` sobre `pgregory.net/rapid` con shrinking determinista.
- **Reproducibilidad**: toda ejecución registra la semilla (`--seed`) y el
  número de iteraciones (`--iterations`). Si aparece un contraejemplo reducido
  (*shrunk counterexample*), se documenta en `## Adversarial` junto con el
  comando exacto para reproducirlo 1:1.
- **Validación cruzada (`pandorx review validate --cross-plan`)**: si `plan.md`
  declara invariantes universales, el validador exige que `review.md` incluya la
  sección `## Adversarial` con evidencia verificable de las propiedades
  ejecutadas o los contraejemplos hallados.

---

## 4. Contenido de `review.md`

```markdown
# Review — <work-item>

## Dictamen
approved | correction_required | escalated

## Specs
- S1 ✅ — `internal/x/y_test.go:44`
- S2 ❌ — ver F2

## Findings
### F2 — <título> (blocker)
- **Dónde:** `internal/x/y.go:88`
- **Spec:** S2
- **Qué:** <el defecto, en una frase>
- **Por qué importa:** <la consecuencia real>
- **Corrección sugerida:** <el arreglo, sin implementarlo>

## Adversarial
- <caso de borde probado y su resultado>

## Verificación observada
- `go test ./...` → ok
- `curl -X POST ...` → 401 con cuenta inactiva ✅
```

**Un finding nombra archivo y línea.** "El código está desordenado" no es un
finding: es una opinión.

**Severidad honesta.** Un blocker es un defecto causado por este trabajo, o una spec
incumplida que se reproduce con input realista. Lo que ya estaba roto antes del work
item es un advisory, no un blocker — y no puede bloquear la entrega.

---

## 5. El dictamen y el bound

| Dictamen | Cuándo | Después |
|---|---|---|
| `approved` | Todas las specs con evidencia, sin blockers | El humano revisa el diff |
| `correction_required` | Hay blockers | **Un batch** de findings al Implementer |
| `escalated` | Tope agotado, o algo crítico | El humano decide. Terminal |

**Una corrección, no un loop.** Los findings vuelven como un batch completo. La
re-review mira **solo esos findings**: no es un barrido nuevo, y no puede introducir
findings nuevos como blocker. Si el mismo blocker sigue fallando tras la corrección,
el work item escala con una decisión concreta.

---

## 6. Checklist de aprobación

- [ ] ¿Cada `S#` tiene evidencia, no una afirmación?
- [ ] ¿El contrato de entrada valida todo lo que dice validar?
- [ ] ¿Los códigos de respuesta coinciden con la matriz del plan?
- [ ] ¿Los tests de integración corren contra la base real, sin mocks en persistencia?
- [ ] ¿Ninguna función supera el umbral razonable de anidamiento?
- [ ] ¿No hay código muerto, logs de depuración ni variables sin uso?
- [ ] ¿Los inputs están protegidos contra inyección y los permisos validados?
- [ ] ¿Las transacciones hacen rollback ante fallo?
- [ ] ¿Los findings de blockers nombran archivo y línea?
- [ ] ¿Descarté como blocker todo lo que ya estaba roto antes de este trabajo?
