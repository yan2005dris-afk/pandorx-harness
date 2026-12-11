# Plan: [A11] Evaluar límites entre varios workers y contención

Status: progress

## 1. Descripción y alcance
[A11] Evaluar límites entre varios workers y contención

Tamaño estimado: S (~10-50 líneas).
Estrategia de entrega: Single Pull Request a `develop`, con caracterización y evidencia; sin cambios de producción.

## 2. Dependencias previas
- A10 #36 merged in PRs #101 and #102
- A09 #35 merged in PR #100

## 3. Specs numeradas
- **S1**: S1: Ensayo con dos procesos — Añadir una prueba de integración que ejecute dos procesos worker de prueba independientes, cada uno con Pool concurrency=2, y que reclamen jobs de una misma SQLite temporal. Usar la API de Pool y el repositorio existentes; no crear un límite global ni cambiar producción.
- **S2**: S2: Medir concurrencia y contención — Sincronizar el inicio de runners fake para observar concurrencia agregada; verificar el límite local de cada proceso, claims únicos y finalización del ensayo. Registrar latencia de Claim por proceso y máximo observado, sin imponer umbrales temporales frágiles.
- **S3**: S3: Decisión y límites — Actualizar el PDD con los resultados y decidir, con el contrato actual y la ausencia/presencia de un presupuesto agregado explícito, si se justifica un límite compartido. Separar evidencia de la recomendación; cualquier mecanismo global queda fuera de este trabajo.

## 4. Contrato de entrada
Workerpool A10, repositorio SQLite actual, dos procesos de prueba, base de datos y archivos de resultado temporales, runner fake sincronizado por loopback.

## 5. Contrato de salida
Prueba determinista del comportamiento de dos procesos y métricas de concurrencia/espera de Claim; decisión fundamentada sobre necesidad de un límite global, registrada en el PDD. Sin cambios de producción, esquema, contratos o política.

## 6. Seguridad y resiliencia
El ensayo no usa proveedores reales ni datos reales. Procesos hijos acotados por timeout y limpieza; coordinación de prueba solo en loopback.
- Destructive Testing Plan:
  Crear DB y archivos auxiliares bajo t.TempDir(); iniciar procesos con exec.CommandContext y un listener 127.0.0.1:0; cerrarlos/cancelarlos en cleanup incluso si falla una aserción; no tocar DB del usuario.

## 7. Archivos afectados
- `internal/orchestration/app/workerpool/multiprocess_test.go`
- `pdd/progress/evaluate-multiprocess-admission-a11.md`
