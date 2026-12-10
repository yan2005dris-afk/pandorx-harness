## Resumen

<!-- Qué cambia y por qué, en dos o tres líneas. -->

## Issue relacionada

<!-- Enlaza la issue: "Closes #123". Si aplica, enlaza el plan PDD aprobado. -->

## Qué cambia

<!-- Lista breve de los cambios, agrupados por área si son varios. -->

## Cómo se probó

<!-- Comandos ejecutados y resultado observado. Para Go usa CGO_ENABLED=0. -->

```bash
go test ./...
```

## Riesgo y reversión

<!-- Qué merece atención (usuarios, datos, compatibilidad) y cómo se revierte. -->

## Checklist

- [ ] `gofmt`, `go vet` y `go test ./...` en verde.
- [ ] Las pruebas nuevas cubren el comportamiento agregado.
- [ ] La documentación (README, `docs/` o ADR) se actualizó en el mismo PR.
- [ ] El mensaje de commit incluye la línea `Risk:`.
- [ ] Si hay cambio de interfaz, adjunto captura o enlace al prototipo.
- [ ] Si el PR completa un work item PDD, la evidencia y el veredicto están registrados en el documento.
