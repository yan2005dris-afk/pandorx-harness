#### Dónde corre el trabajo

Cada job en background corre en un **worktree git aislado**,
`.pandorx/worktrees/<job_id>`, sobre la rama `worktree/<job_id>` ramificada
del `HEAD` del repo. Dos jobs con `--concurrency 5` nunca escriben el mismo
árbol: el índice y los archivos del workspace principal no se tocan.

Si el job dejó cambios, al terminar se commitean en `worktree/<job_id>` y se
persiste además `.pandorx/worktrees/<job_id>.patch` y `<job_id>.branch`: para
inspeccionar el trabajo, mirá esa rama o el patch, no el árbol principal. Si
no dejó cambios, el worktree y la rama se eliminan.

Si el workspace **no** es un repositorio git, el job corre en el workspace
compartido (queda registrado como `worktree=skipped` en stderr del worker).
