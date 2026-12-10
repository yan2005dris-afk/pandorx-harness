# Task: Centralizar y proteger las transiciones de estado del Job

Slug: job-state-machine
Status: active
Date: 2026-12-10

## Context

La issue #7 observa que operaciones distintas mutan el estado del Job con predicados y reglas dispersos. Los PRs #16–#20, #22–#25 y #85 ya añadieron fencing y correcciones puntuales; esta tarea debe partir de esos contratos en `develop`, mapear todas las transiciones restantes y establecer una política coherente sin introducir estados o semánticas nuevas por anticipado.

## Specs

- **S1. Inventario:** registrar cada transición y sus callers, estado inicial/final, autorización, propiedad de lease, campos cambiados, resultado ante concurrencia y auditoría/evento asociado.
- **S2. Contrato central:** definir en dominio una tabla o función pura de transiciones permitidas para los estados existentes, incluyendo pausas humanas y estados terminales. No añadir `retry_wait`, `cancelling` ni `cancelled` sin evidencia y decisión aparte.
- **S3. Persistencia protegida:** las escrituras SQL aplican estado de origen y, para operaciones del worker, propietario, generación y vigencia del lease en una única mutación condicional. Conflictos o transiciones inválidas devuelven errores identificables y no alteran otros campos.
- **S4. Comportamiento compatible:** conservar los flujos actuales de aprobación humana, reanudación, recuperación de lease y administración autorizada; no reescribir historial ni cambiar estados terminales existentes.
- **S5. Auditoría:** documentar qué transiciones producen eventos durables hoy y cuáles quedan fuera; reutilizar el mecanismo existente. Si lograr cobertura atómica exige un evento nuevo o ampliar #19, detenerse y presentar un plan específico, no crear una tabla paralela.
- **S6. Verificación:** pruebas de tabla de transición, terminales, callers principales, concurrencia con SQLite independiente y `-race`; suite CI según los gates disponibles.

## Tasks

- [ ] T1: Inventariar transiciones/callers actuales sobre `develop`.
- [ ] T2: Definir y aprobar el contrato de transiciones para estados existentes.
- [ ] T3: Implementar los guards centralizados preservando lease y autorización.
- [ ] T4: Probar transiciones concurrentes, terminales y flujos humanos.
- [ ] T5: Documentar cobertura y límites de eventos; enlazar evidencia en #7.
