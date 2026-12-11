# Plan: [A09] Caracterizar admisión y reserva antes del claim

Status: progress

## 1. Descripción y alcance
[A09] Caracterizar admisión y reserva antes del claim

Tamaño estimado: S (~10-50 líneas).
Estrategia de entrega: Single Pull Request a `develop`.

## 2. Dependencias previas
- A01 #27 merged: worker runtime characterization
- A05 #31 merged: worker configuration inventory
- A08 #34 completed: administrative transition CAS

## 3. Specs numeradas
- **S1**: S1: Límite efectivo de concurrencia — Añadir pruebas deterministas del worker que demuestren capacidad 1 y N bajo saturación, verificando que la ejecución concurrente nunca supera el límite configurado.
- **S2**: S2: Admisión antes de claim y orden observable — Caracterizar que la reserva de capacidad/memoria ocurre antes del claim y documentar exactamente las garantías de orden que ofrece el store actual, sin asumir FIFO si no está garantizado.
- **S3**: S3: Alcance y límites operativos — Registrar evidencia y limitaciones: límites de slots y gate son por proceso; describir interacción con native overflow sin duplicar sus pruebas existentes; excluir coordinación global multiproceso (A11 #37).

## 4. Contrato de entrada
Worker CLI existente, job service SQLite temporal, proveedor de prueba bloqueable, concurrency fija y admission gate controlado.

## 5. Contrato de salida
Pruebas de caracterización deterministas y evidencia/documentación PDD que establecen capacidad 1/N, comportamiento al saturarse, claim/admisión y alcance por proceso.

## 6. Seguridad y resiliencia
Pruebas aisladas sin proveedores reales ni modificación de datos de usuario; no cambiar contratos, esquema ni política de ejecución.
- Destructive Testing Plan:
  Usar SQLite y workspace efímeros bajo t.TempDir(); controlar proveedor y memoria mediante fakes; cancelar contextos y liberar goroutines en cleanup.

## 7. Archivos afectados
- `cmd/pandorx/worker_cmd_test.go`
- `pdd/progress/characterize-worker-admission-a09.md`
