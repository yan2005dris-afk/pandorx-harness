# Plan: Contrato versionado de suscripción y respuesta (A24)

Status: progress

## 1. Descripción y alcance
Contrato versionado de suscripción y respuesta (A24)

Tamaño estimado: S (~100-250 líneas entre contrato y fixtures).
Estrategia de entrega: Un PR documental a develop para el contrato y fixtures; cualquier código de producción que la caracterización revele como necesario se detiene y requiere ajustar el PDD.

El contrato será independiente del transporte. No se asumirá que existe un servidor IPC, socket, endpoint HTTP o proceso daemon. El nombre de versión y la estructura exacta de envelopes se fijarán al contrastar convenciones del repositorio, manteniendo fixtures JSON legibles y una evolución explícita.

## 2. Dependencias previas
- docs/architecture/job-event-activity-log-contract.md
- cmd/pandorx/status_watch.go
- cmd/pandorx/status_cmd.go
- A20 (#46), A21 (#47), A22 (#48) y A23 (#49) mergeadas

## 3. Specs numeradas
- **S1**: Contrato de suscripción — Especificar un envelope versionado de petición y respuesta de suscripción, con fixtures para petición, aceptación, evento, error y cursor. Separar la aceptación de la solicitud de la confirmación durable de una transición.
- **S2**: Semántica de ciclo de vida — Documentar cursor exclusivo y reanudación según el feed durable existente, y distinguir cerrar/desconectar un cliente de cancelar el Job. No prometer reproducción de logs, actividad, spans ni snapshots no persistidos.
- **S3**: Compatibilidad y límites — Definir reglas de versión y comportamiento de errores compatibles con los contratos existentes, sin implementar transporte, endpoint, servidor ni cambios de producción. Marcar como explícitas las decisiones aún no respaldadas por implementación.
- **S4**: Evidencia reproducible — Validar fixtures contra el contrato y anotar pruebas, resultados, limitaciones y referencias verificables usando datos sintéticos y recursos temporales cuando una prueba sea destructiva.

## 4. Contrato de entrada
Contrato actual de eventos y actividad en `docs/architecture/job-event-activity-log-contract.md`; salida JSON de `cmd/pandorx/status_watch.go`; flags y semántica de `cmd/pandorx/status_cmd.go`; feed durable con cursor global exclusivo; y consumidores posteriores indicados por A24 (#51, #74, #80 y #83). La caracterización distinguirá hechos implementados de propuestas de protocolo.

## 5. Contrato de salida
Documento de arquitectura versionado y fixtures JSON autocontenidos, como mínimo: petición de suscripción, respuesta de aceptación, evento durable, respuesta de error y cursor de reanudación. El contrato expresará cómo se identifica la versión, qué significa que una suscripción haya sido aceptada, cómo se representa la transición durable confirmada, qué cursor se devuelve/consume y cómo se cierra la suscripción. La aceptación de una petición no confirmará por sí misma una transición del Job.

El cursor sigue siendo exclusivo y corresponde al feed durable existente. El contrato no promete replay de logs, spans, output/error ni snapshots de actividad. Una desconexión o cierre de cliente termina esa suscripción; cancelar el Job requiere una operación separada y explícita, fuera de esta unidad.

## 6. Seguridad y resiliencia
El feed durable contiene metadatos de ciclo de vida y no contenido de ejecución sensible. El contrato no debe filtrar task, output, error, logs ni spans. Desconectar un cliente no cancela el Job. Preservar compatibilidad y mantener el cursor global exclusivo.
- Destructive Testing Plan:
  Cualquier prueba destructiva usará SQLite y datos sintéticos en directorios temporales; no tocar bases reales ni datos de usuario.

## 7. Archivos afectados
- `docs/architecture/job-subscription-protocol-v1.md` (nuevo; adaptar nombre a la convención existente si la auditoría lo indica)
- `docs/architecture/fixtures/job-subscription/v1/` (fixtures de request, accepted response, durable event, error y cursor)
- Archivos de producción y el contrato de eventos existente solo se leen durante caracterización; no se editan dentro de este alcance salvo que el plan se revise y vuelva a aprobar.

## 8. Verificación y evidencia esperada
- **S1–S3 | Requerido: sí | Estado: passed — Caracterización de fuentes.**
  - Comandos exactos:
    ```sh
    git -C ../pandorx-harness-a24 show HEAD:docs/architecture/job-event-activity-log-contract.md | sed -n '7,33p;35,51p;53,79p' && git -C ../pandorx-harness-a24 show HEAD:cmd/pandorx/status_watch.go | sed -n '86,95p;97,161p;163,176p' && git -C ../pandorx-harness-a24 show HEAD:cmd/pandorx/status_cmd.go | sed -n '39,52p;96,101p;241,288p' && git -C ../pandorx-harness-a24 show HEAD:docs/architecture/runtime-characterization-v1.md | sed -n '1,8p;28,44p'
    ```
  - Resultado: código 0; el feed y su cursor son durables/globales/exclusivos; `status --watch` emite snapshots de actividad y `--follow-checkpoints` sigue eventos durables con posible pregunta de estado actual; el CLI no expone un transporte first-party de suscripción. Los envelopes siguientes se marcan como propuestas.
  - Referencias: [`job-event-activity-log-contract.md`](../../docs/architecture/job-event-activity-log-contract.md#L7-L51), [`status_watch.go`](../../cmd/pandorx/status_watch.go#L86-L176), [`status_cmd.go`](../../cmd/pandorx/status_cmd.go#L39-L101), [`runtime-characterization-v1.md`](../../docs/architecture/runtime-characterization-v1.md#L28-L44). Salida de terminal local, sin enlace persistente.
- **S1, S2, S3, S4 | Requerido: sí | Estado: passed — Fixtures y seguridad.**
  - Comando exacto:
    ```sh
    cd ../pandorx-harness-a24 && python3 -c 'import datetime,json,pathlib; p=pathlib.Path("docs/architecture/fixtures/job-subscription/v1"); names=("subscribe.json","accepted.json","job-event.json","error.json","cursor.json"); f={n:json.loads((p/n).read_text()) for n in names}; r,a,e,x,c=(f[n] for n in names); ev=e["event"]; assert all(v["protocol"]=="pandorx.job-subscription" and v["version"]==1 for v in f.values()); assert r["type"]=="subscribe" and isinstance(r["after_cursor"],int) and r["after_cursor"]>=0; assert a["type"]=="accepted" and a["request_id"]==r["request_id"] and a["job_id"]==r["job_id"] and a["after_cursor"]==r["after_cursor"] and "event" not in a; assert e["type"]=="job_event" and ev["kind"]=="job_state" and ev["job_id"]==r["job_id"] and ev["cursor"]>r["after_cursor"]; datetime.datetime.fromisoformat(ev["created_at"].replace("Z","+00:00")); assert x["type"]=="error" and x["error"]["code"] in {"unsupported_version","invalid_cursor"}; assert c["type"]=="cursor" and c["after_cursor"]==ev["cursor"] and c["semantics"]=="exclusive"; text=json.dumps(f).lower(); assert not any("\""+k+"\"" in text for k in ("task","prompt","output","logs","log","spans","span","activity","question","heartbeat")); print("PASS: 5 valid v1 JSON fixtures; acceptance/event separation, cursor chain, error, timestamp and sensitive-field checks")'
    ```
  - Resultado: código 0; `PASS: 5 valid v1 JSON fixtures; acceptance/event separation, cursor chain, error, timestamp and sensitive-field checks`.
  - Referencia de salida: stdout local sin artefacto persistente; fixtures en [`fixtures/job-subscription/v1/`](../../docs/architecture/fixtures/job-subscription/v1/).
- **S4 | Requerido: sí | Estado: passed — Whitespace.**
  - Comando exacto: `git -C ../pandorx-harness-a24 diff --check && git -C ../pandorx-harness-a24 diff --cached --check`.
  - Resultado: código 0, sin salida.
- **S4 | Requerido: sí | Estado: inconclusive — Medidor PDD de PR.**
  - Comando exacto: `cd ../pandorx-harness-a24 && pandorx pdd pr-size --base develop --head HEAD`.
  - Resultado: código 0; `PR diff develop...HEAD (merge base ddd09e387e9897e205b7e512ec8c53aa709babd7): +0 -0, 0/600 counted lines`. `HEAD` aún es el mismo commit que `develop`, así que el comando no midió el contenido staged/no confirmado. No se crea un commit solo para alterar esta medición.
  - Salida local sin enlace persistente; se conserva como evidencia no concluyente, no como aprobación del tamaño.
- **S4 | Requerido: sí | Estado: passed — Tamaño del diff de trabajo.**
  - Comando exacto: `git -C ../pandorx-harness-a24 diff --cached --numstat | awk '{added += $1; deleted += $2} END {printf "TOTAL: +%d -%d = %d counted lines (limit 600)\n", added, deleted, added + deleted}'`.
  - Resultado final: código 0, `TOTAL: +256 -0 = 256 counted lines (limit 600)`. El conteo staged incluye el plan, contrato y fixtures; `pr-size` sigue inconcluso hasta que exista un commit.
- **S4 | Requerido: no | Estado: not_run — Build, pruebas Go y CI.**
  - Comando/job: ninguno; omitidos por ser un cambio solo documental/fixtures, sin código de producción ni PR/CI solicitado. La validación ejecutada cubre sintaxis y coherencia de los JSON; no valida interoperabilidad runtime.
- No se ejecutó prueba destructiva; no se usó almacenamiento persistente ni datos reales. No se implementó transporte ni se afirma interoperabilidad runtime.

## 9. Memoria y procedencia
- Contexto local consultado: `pandorx memory search "A24 versioned subscription response protocol IPC event stream cursor"`; no apareció una decisión aprobada específica de A24. Sí se recuperó el procedimiento de A23 y decisiones previas sobre el feed/cursor.
- Fuentes del repositorio: `docs/architecture/job-event-activity-log-contract.md`, `cmd/pandorx/status_watch.go`, `cmd/pandorx/status_cmd.go` y issue #50.
- Al cerrar la implementación, registrar una memoria de proyecto solo si el contrato queda aprobado como decisión durable; citar el PR o commit integrado. No registrar como decisión aprobada este plan antes de su aprobación humana.
