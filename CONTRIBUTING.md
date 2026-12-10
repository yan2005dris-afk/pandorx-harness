# Cómo contribuir

Gracias por tu interés en pandorx. Este documento describe el flujo de trabajo del repositorio: ramas, commits, revisiones, versiones y banderas de funcionalidad.

## Requisitos

- Go 1.27 o superior
- Docker (para la verificación en sandbox y las pruebas de instalación limpia)
- `golangci-lint` opcional; el CI corre `gofmt`, `go vet` y `go test`

## Puesta en marcha

```bash
git clone https://github.com/yan2005dris-afk/pandorx-harness.git
cd pandorx-harness
go build -o bin/pandorx ./cmd/pandorx
go test ./...
```

## Modelo de ramas (Git Flow)

| Rama | Propósito | Se protege |
|---|---|---|
| `main` | Solo versiones publicadas. Cada commit corresponde a un tag `vX.Y.Z`. | Sí |
| `develop` | Integración continua de lo que será la próxima versión. Rama por defecto. | Sí |
| `feature/<nombre>` | Una funcionalidad o cambio. Sale de `develop` y vuelve a `develop` por PR. | No |
| `release/<version>` | Estabilización previa a publicar. Sale de `develop`, se fusiona en `main` y de vuelta en `develop`. | No |
| `hotfix/<nombre>` | Corrección urgente sobre `main`. Vuelve a `main` y a `develop`. | No |

Reglas:

1. Nadie empuja directo a `main` ni a `develop`; todo entra por pull request.
2. Una rama de trabajo vive días, no semanas. Si dura más, se parte o se protege con una bandera.
3. Los PR a `develop` usan *squash merge*. Las fusiones de `release/*` y `hotfix/*` a `main` usan merge commit para conservar el tag.
4. Borra la rama remota al fusionar.

## Mensajes de commit

Formato convencional:

```
<tipo>(<alcance>): <resumen en imperativo>

<cuerpo opcional>

Risk: <item N (motivo) | none (motivo)>
```

Tipos: `feat`, `fix`, `docs`, `test`, `refactor`, `chore`, `ci`. La línea `Risk:` escala el cambio según el tamaño de la tarea (los items viven en la guía de PDD del proyecto).

## Pull requests

- Un PR resuelve un solo problema y enlaza su tarea o issue.
- Incluye pruebas en el mismo commit que el comportamiento.
- El CI debe estar en verde: `lint and vet`, `test (ubuntu-latest)` y `build (ubuntu-latest)`.
- Para cambios de arquitectura, sigue el diseño hexagonal de `docs/decisions/0020` y actualiza el ADR correspondiente en `docs/decisions/`.
- Los cambios de interfaz de usuario incluyen captura o enlace al prototipo.

## Versiones y releases

Se usa versionado semántico: `vMAJOR.MINOR.PATCH`.

| Tipo | Ejemplo | Cuándo |
|---|---|---|
| Pre-release | `v0.2.0-rc.1` | Estabilización en `release/0.2.0`; puede ser público y no se marca "latest". |
| Release | `v0.2.0` | Fusión de `release/0.2.0` en `main`. |
| Hotfix | `v0.2.1` | Corrección urgente desde `main`. |

El flujo es:

1. Crear `release/<version>` desde `develop`.
2. Subir la versión en el código y en `pandorx.rb` si aplica.
3. Tag de pre-release `v<version>-rc.N` y verificar el workflow **Release**.
4. Fusionar en `main`, tag `v<version>` y publicar el GitHub Release (goreleaser adjunta los binarios).
5. Fusionar `main` de vuelta en `develop`.

## Feature flags

Para este proyecto se prefieren banderas de **configuración**, no un servicio externo:

- Una funcionalidad incompleta entra detrás de una clave de configuración o variable de entorno leída desde `internal/governance`.
- La bandera se documenta en el PR con: nombre, valor por defecto, quién la activa y cuándo se elimina.
- Regla de retiro: toda bandera se elimina o se promueve a comportamiento fijo dentro de dos versiones.
- Para experimentos de compilación (código opcional) se pueden usar build tags de Go, nunca para cambiar comportamiento en producción.

No se usan ramas largas de funcionalidad como sustituto de banderas.

## Seguridad

No reportes vulnerabilidades en issues públicos. Sigue [`SECURITY.md`](SECURITY.md).

## Licencia

Al contribuir aceptas que tu aporte se publique bajo la licencia MIT del repositorio.
