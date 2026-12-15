# Task: [A31.1] Inventariar arranque, parada y propietarios del runtime

Slug: inventory-runtime-startup-ownership-a31-1
Status: review
Date: 2026-12-15

## Context

[A31.1] Inventariar arranque, parada y propietarios del runtime

## Specs

S1. Mapear entrypoints y modos de proceso: Inspeccionar la composición CLI actual y las rutas de arranque de los modos standalone/foreground, worker --once y worker continuo. Registrar procesos padre/hijo y señales/contextos que inician o terminan cada modo; distinguir hechos del código, comportamiento cubierto por tests y arquitectura objetivo.
S2. Inventariar componentes y ownership de recursos: Para los componentes relevantes del runtime (composición/configuración, worker pool, admisión, SQLite, ejecución de providers/procesos hijos, worktrees, broker/IPC y observadores), identificar quién los crea, quién los usa y quién cancela/cierra sus recursos. Marcar ownership por proceso, recursos compartidos mediante SQLite y componentes externos; no proponer un daemon obligatorio.
S3. Documentar secuencias de startup y shutdown: Producir un diagrama simple y una tabla que muestren orden de arranque/parada para CLI standalone y worker. Registrar plazos, waits, cancelaciones y limpieza solo cuando estén demostrados por implementación o tests. Enlazar las pruebas existentes pertinentes sin ejecutar ni añadir pruebas en este ítem documental.
S4. Registrar límites y decisión de seguimiento: Comparar el runtime observado con el alcance A31 sin tratar el Plan Maestro como implementación. Documentar brechas verificadas, incertidumbres y si A31.2 necesita definir un contrato de supervisor/drain; no modificar CLI, procesos, configuración ni comportamiento, y mantener la épica #65 abierta.

## Tasks

- [x] T1: Auditar entrypoints y modos de proceso en develop
- [x] T2: Rastrear ownership y cleanup de componentes/recursos
- [x] T3: Documentar secuencias observadas, límites y follow-up A31.2
- [x] T4: Validar estructura PDD, enlaces, diff y tamaño del PR

## Log

- L1: Task scaffolded for slug "inventory-runtime-startup-ownership-a31-1": [A31.1] Inventariar arranque, parada y propietarios del runtime.
- L2: Auditoría documental read-only en base d235245; mapeados CLI, worker, detached spawner, proceso provider, worktree, broker y límites de señal/shutdown.
- L3: No se ejecutaron tests ni procesos; PDD y diff se validaron localmente; sin cambios de producción.
