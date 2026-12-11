# Task: A06 Extraer resolución común de configuración del worker

Slug: worker-effective-config-a06
Status: active
Date: 2026-12-11

## Context

A06 Extraer resolución común de configuración del worker

## Specs

S1. Resolución única de concurrencia efectiva: Extraer un resolver común para la configuración de concurrencia que hoy consumen worker, spawner y comprobación de saturación, manteniendo defaults, override PANDORX_WORKER_CONCURRENCY, auto, valor explícito, clamp y autoscaling por cantidad encolada.
S2. Compatibilidad observada: Conservar argumentos del worker, valores por defecto, decisiones de admisión, comportamiento de saturación y mensajes/errores existentes en los caminos aprobados.
S3. Evidencia de precedencia: Añadir pruebas de tabla que documenten precedencia de flag, entorno, default y cola, incluyendo entorno inválido, cero/negativo y valores límite; registrar comandos y resultados en el PDD.

## Tasks

- [ ] T1: Verificar tabla A05 y contratos actuales: Contrastar #29–#31 y ejecutar pruebas focalizadas para capturar defaults, precedencias, autoscaling y límites antes de editar.
- [ ] T2: Extraer resolver compartido: Implementar la API interna en la capa adecuada y migrar los consumidores sin modificar resultados observables.
- [ ] T3: Verificar compatibilidad y tamaño: Ejecutar pruebas de paquetes afectados, revisar diff contra origin/develop y medir límite de 600 líneas.

## Log

- L1: Task scaffolded for slug "worker-effective-config-a06": A06 Extraer resolución común de configuración del worker.
