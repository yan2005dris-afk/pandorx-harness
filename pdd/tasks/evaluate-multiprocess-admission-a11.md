# Task: [A11] Evaluar límites entre varios workers y contención

Slug: evaluate-multiprocess-admission-a11
Status: active
Date: 2026-12-11

## Context

[A11] Evaluar límites entre varios workers y contención

## Specs

S1. S1: Ensayo con dos procesos: Añadir una prueba de integración que ejecute dos procesos worker de prueba independientes, cada uno con Pool concurrency=2, y que reclamen jobs de una misma SQLite temporal. Usar la API de Pool y el repositorio existentes; no crear un límite global ni cambiar producción.
S2. S2: Medir concurrencia y contención: Sincronizar el inicio de runners fake para observar concurrencia agregada; verificar el límite local de cada proceso, claims únicos y finalización del ensayo. Registrar latencia de Claim por proceso y máximo observado, sin imponer umbrales temporales frágiles.
S3. S3: Decisión y límites: Actualizar el PDD con los resultados y decidir, con el contrato actual y la ausencia/presencia de un presupuesto agregado explícito, si se justifica un límite compartido. Separar evidencia de la recomendación; cualquier mecanismo global queda fuera de este trabajo.

## Tasks

- [ ] T1: Auditar claim SQLite, busy handling y límite process-local tras A10
- [ ] T2: Crear el helper de proceso de prueba y el ensayo compartido con SQLite temporal
- [ ] T3: Medir y comprobar concurrencia local/agregada, unicidad de claims y latencia
- [ ] T4: Registrar evidencia, decisión y limitaciones en PDD

## Log

- L1: Task scaffolded for slug "evaluate-multiprocess-admission-a11": [A11] Evaluar límites entre varios workers y contención.
