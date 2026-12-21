### Generar un plan sin gastar tokens en boilerplate

`pandorx pdd scaffold` genera de forma determinística `pdd/tasks/<slug>.md`
y `pdd/plan/<slug>.md` con las 7 secciones canónicas, valida el
resultado con el validador estricto (`ValidatePlanContentWithOptions`
con `strict=true`). No escribe `pdd/board.md`. El plan
generado siempre declara `Tamaño estimado:` y `Estrategia de entrega:`.

```json
{"slug": "mi-feature", "title": "Mi feature", "size": "M",
 "delivery_strategy": "Single Pull Request a `develop`.",
 "dependencies": ["internal/orchestration/pdd_plan_validator.go"],
 "specs": [{"title": "Primera spec", "description": "Hace la primera cosa"}],
 "input_contract": "JSON con slug y título.",
 "output_contract": "Archivos generados en disco.",
 "security_resilience": {"description": "Sin operaciones destructivas.",
   "destructive_testing_plan": "sandbox validation in t.TempDir()"},
 "files": ["internal/pdd/plan_scaffold/service.go"],
 "tasks": [{"title": "Implementar scaffolder"}]}
```

Si el plan toca archivos de alto riesgo (sqlite, bbolt, migration,
schema, state.go) y la Sección 6 no declara un Destructive Testing Plan
con palabras clave de sandbox/ephemeral/destructive/rollback/stress,
la herramienta falla y **no deja archivos parciales** en disco. Con el
slug ya existente también falla cerrado, sin sobrescribir.

Equivalente CLI: `pandorx pdd scaffold --slug=<slug> --from-json=<file|->`
(que acepta el mismo JSON, o flags `--title`, `--size`, `--description`).
