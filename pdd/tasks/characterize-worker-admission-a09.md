# Task: [A09] Caracterizar admisión y reserva antes del claim

Slug: characterize-worker-admission-a09
Status: active
Date: 2026-12-11

## Context

[A09] Caracterizar admisión y reserva antes del claim

## Specs

S1. S1: Límite efectivo de concurrencia: Añadir pruebas deterministas del worker que demuestren capacidad 1 y N bajo saturación, verificando que la ejecución concurrente nunca supera el límite configurado.
S2. S2: Admisión antes de claim y orden observable: Caracterizar que la reserva de capacidad/memoria ocurre antes del claim y documentar exactamente las garantías de orden que ofrece el store actual, sin asumir FIFO si no está garantizado.
S3. S3: Alcance y límites operativos: Registrar evidencia y limitaciones: límites de slots y gate son por proceso; describir interacción con native overflow sin duplicar sus pruebas existentes; excluir coordinación global multiproceso (A11 #37).

## Tasks

- [ ] T1: Auditar garantías actuales de claim y admission gate
- [ ] T2: Añadir pruebas de capacidad 1/N y saturación en el worker
- [ ] T3: Verificar secuencia admission-before-claim y documentar límites de orden
- [ ] T4: Registrar comandos, resultados, limitaciones y referencias de dependencias

## Log

- L1: Task scaffolded for slug "characterize-worker-admission-a09": [A09] Caracterizar admisión y reserva antes del claim.
