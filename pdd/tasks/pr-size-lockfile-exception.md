# Task: Eximir el lockfile de pnpm del límite de tamaño del PR

Slug: pr-size-lockfile-exception
Status: active
Date: 2026-12-12

## Context

El gate `.github/workflows/pr-size.yml` aplica 600 líneas a todo el diff textual. El segundo PR apilado para U01 contiene 802 líneas de `pnpm-lock.yaml` más el cambio del Taskfile, así que el gate rechaza el diff aunque el código del PoC quede en 552 líneas. El lockfile registra la resolución reproducible del frontend y la versión de pnpm 12.26.0.

Este trabajo mantiene el límite para cambios de código y agrega una excepción explícita, estrecha y visible para `pnpm-lock.yaml`. No ignora el archivo ni desactiva la comprobación general.

## Specs

S1. El comando `pandorx pdd pr-size` excluye del límite de 600 líneas únicamente los cambios textuales cuyo path final sea `pnpm-lock.yaml`.
S2. El comando informa cuántas líneas añadió/eliminó del lockfile excluido y sigue contando todas las demás rutas.
S3. El límite continúa fallando si las rutas restantes superan 600 líneas; `package-lock.json` y otros archivos grandes siguen sujetos al límite.
S4. Las pruebas cubren lockfile grande permitido, cambio ordinario grande rechazado, y combinación de lockfile grande con código sobre el límite rechazada.

## Tasks

- [ ] T1: Caracterizar `MeasurePRDiff` y el contrato de salida actual.
- [ ] T2: Implementar allowlist exacta de `pnpm-lock.yaml` y exponer sus contadores.
- [ ] T3: Añadir pruebas regresivas y actualizar la evidencia PDD.
- [ ] T4: Verificar el caso real de U01 contra develop y revisar el límite restante.

## Log

- L1: Scaffolded tras confirmar que el gate cuenta todos los cambios textuales y el lockfile de U01 lo excede por sí solo.
- L2: Se buscaron issues existentes sobre lockfiles y el gate; no se encontró una issue abierta o cerrada que cubra esta excepción.
- L3: PDD preparado en `pdd/plan/pr-size-lockfile-exception.md`; pendiente de aprobación humana antes de modificar código.
