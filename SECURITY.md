# Política de seguridad

## Versiones soportadas

La rama `main` y la última versión publicada reciben correcciones de seguridad.

| Versión | Soporte |
|---|---|
| Última release `vX.Y.Z` | Sí |
| Versiones anteriores | Solo si la corrección aplica sin cambios incompatibles |

## Cómo reportar una vulnerabilidad

No abras un issue público. Escribe a **yan.2005dris@gmail.com** con:

- Descripción del problema y su impacto.
- Pasos para reproducirlo o prueba de concepto.
- Versión afectada (`pandorx version`) y sistema operativo.

Recibirás acuse de recibo en un plazo de 72 horas. Si el reporte se acepta, se prepara un `hotfix/*` sobre `main`, se publica un parche y se te acredita en el aviso si lo deseas.

## Alcance

El sandbox de verificación se ejecuta sin red por diseño; cualquier escape de ese aislamiento, exposición de credenciales o ejecución de código fuera del workspace es una vulnerabilidad de alta prioridad.
