# Progreso PDD: Tokens Aurora configurables y componentes base (U02)

Status: progress

El plan aprobado completo permanece en el task SQLite `aurora-configurable-tokens-u02`. La base actualizada de `origin/develop` fue `451b818a93b7d771869b5caf49f2a7d9be843d4b`; el cambio se limita a la PoC y a este registro. No se cerró la issue, abrió PR ni ejecutó revisión automática.

## 8. Ejecución y evidencia

### Corrección del hallazgo de revisión manual (2026-12-12)

- **C30 — Contrato ARIA de `Field`** — Specs: S2, S3; requerido: sí; estado: `passed`. Comando exacto en el bloque; cwd `experiments/studio-wails-poc/frontend`; código 0; seis casos pasan: combinación y orden estable de `aria-describedby`, deduplicación, conservación de `aria-invalid` true/false sin error, `true` forzado con error, etiqueta y anuncio `role="alert"`. Antes de la corrección, el reproductor equivalente dio cinco fallos; después pasan los seis. Sin CI ni enlace de salida persistente.
- **C31 — Build frontend** — Specs: S6; requerido: sí; estado: `passed`. Comando: `pnpm run build` (cwd frontend); código 0; TypeScript y Vite 8.2.4 compilaron 16 módulos; CSS 3.33 kB y JS 142.90 kB. El build creó temporalmente `pnpm-lock.yaml`; C33 registra la detección y C34 la limpieza/verificación final.
- **C32 — Instalación prescrita** — Specs: S6; requerido: sí; estado: `passed`. Comando: `pnpm install --lockfile=false` (cwd frontend); código 0; `Already up to date`, pnpm 12.26.0.
- **C33 — Ausencia inmediata de lockfile** — Specs: S5, S6; requerido: no; estado: `failed`. Comando: `test ! -e pnpm-lock.yaml && test ! -e experiments/studio-wails-poc/frontend/pnpm-lock.yaml && printf 'No frontend or workspace pnpm lockfile\n'` (cwd frontend); código 1, sin stdout; el lockfile temporal del build aún existía. No queda en el árbol final; C34 verifica su retirada.
- **C34 — Alcance, tamaño e higiene final** — Specs: S5, S6; requerido: sí; estado: `passed`. Comando exacto abajo (cwd frontend); código 0; diff de código 193/400 líneas, total con PDD 458/600, siete archivos dentro de Section 7, sin archivos sin seguimiento, `git diff --check` limpio y lockfile ausente. Sin CI ni enlace de salida persistente.
- Sin CI; las salidas locales se registran aquí, sin enlace persistente. El PDD permanece en `progress` para revisión humana; no se abrió PR, no se cerró la issue ni se solicitó revisión Pandorx.

```sh
node --input-type=module <<'NODE'
import assert from 'node:assert/strict'
import { createRequire } from 'node:module'
import { readFileSync } from 'node:fs'
import ts from 'typescript'
const require = createRequire(`${process.cwd()}/package.json`)
const source = readFileSync('src/components.tsx', 'utf8')
const code = ts.transpileModule(source, { compilerOptions: { jsx: ts.JsxEmit.ReactJSX, module: ts.ModuleKind.CommonJS, target: ts.ScriptTarget.ES2020 } }).outputText
const component = { exports: {} }
new Function('require', 'module', 'exports', code)(require, component, component.exports)
const React = require('react')
const render = (props) => require('react-dom/server').renderToStaticMarkup(React.createElement(component.exports.Field, props))
const input = (html) => html.match(/<input\b[^>]*>/)?.[0] ?? ''
const cases = [
  ['consumer description combines before helper id', { id: 'profile', label: 'Profile', helperText: 'Helpful', 'aria-describedby': 'hint legal' }, (html) => /aria-describedby="hint legal profile-message"/.test(input(html))],
  ['describedby references deduplicate in stable order', { id: 'profile', label: 'Profile', helperText: 'Helpful', 'aria-describedby': 'hint profile-message hint' }, (html) => /aria-describedby="hint profile-message"/.test(input(html))],
  ['explicit aria-invalid=false remains without error', { id: 'profile', label: 'Profile', 'aria-invalid': false }, (html) => /aria-invalid="false"/.test(input(html))],
  ['explicit aria-invalid=true remains without error', { id: 'profile', label: 'Profile', 'aria-invalid': true }, (html) => /aria-invalid="true"/.test(input(html))],
  ['error forces invalid and keeps description, label, and alert', { id: 'profile', label: 'Profile', error: 'Required', 'aria-describedby': 'hint', 'aria-invalid': false }, (html) => /aria-describedby="hint profile-message"/.test(input(html)) && /aria-invalid="true"/.test(input(html)) && html.includes('<label for="profile">Profile</label>') && /<p id="profile-message"[^>]*role="alert">Required<\/p>/.test(html)],
  ['consumer description remains without helper or error', { id: 'profile', label: 'Profile', 'aria-describedby': 'hint' }, (html) => /aria-describedby="hint"/.test(input(html))],
]
for (const [name, props, verify] of cases) { assert.ok(verify(render(props)), name); console.log(`PASS ${name}`) }
NODE
```

```text
PASS consumer description combines before helper id
PASS describedby references deduplicate in stable order
PASS explicit aria-invalid=false remains without error
PASS explicit aria-invalid=true remains without error
PASS error forces invalid and keeps description, label, and alert
PASS consumer description remains without helper or error
```

```sh
cd ../../../ && git diff --check && node -e 'const cp=require("node:child_process"),rows=cp.execFileSync("git",["diff","--numstat","origin/develop"],{encoding:"utf8"}).trim().split(/\r?\n/).filter(Boolean).map(x=>{const [a,d,...p]=x.split("\t");return {add:Number(a),del:Number(d),path:p.join("\t")}}),allowed=new Set(["experiments/studio-wails-poc/frontend/src/App.tsx","experiments/studio-wails-poc/frontend/src/App.css","experiments/studio-wails-poc/frontend/src/components.tsx","experiments/studio-wails-poc/frontend/src/theme/README.md","experiments/studio-wails-poc/frontend/src/theme/aurora-theme.example.json","experiments/studio-wails-poc/frontend/src/theme/aurora-theme.schema.json","pdd/progress/aurora-configurable-tokens-u02.md"]),code=rows.filter(x=>!x.path.startsWith("pdd/")).reduce((n,x)=>n+x.add+x.del,0),total=rows.reduce((n,x)=>n+x.add+x.del,0),untracked=cp.execFileSync("git",["ls-files","--others","--exclude-standard"],{encoding:"utf8"}).trim();if(rows.some(x=>!allowed.has(x.path)))throw Error("out-of-scope tracked file");if(untracked)throw Error(`untracked files: ${untracked}`);if(code>400||total>600)throw Error(`size gate failed: code ${code}/400; total ${total}/600`);console.log(`PASS: code diff ${code}/400 lines; total including PDD ${total}/600 lines; ${rows.length} changed files within Section 7; no untracked files.`)' && test ! -e experiments/studio-wails-poc/frontend/pnpm-lock.yaml && printf 'PASS: frontend pnpm-lock.yaml absent\n' && git status --short --untracked-files=all
```

```text
PASS: code diff 193/400 lines; total including PDD 458/600 lines; 7 changed files within Section 7; no untracked files.
PASS: frontend pnpm-lock.yaml absent
 M experiments/studio-wails-poc/frontend/src/components.tsx
 M pdd/progress/aurora-configurable-tokens-u02.md
```

### Final verification (2026-12-12)
- **C22 install** — S6; required: yes; state: `passed`; `pnpm install --lockfile=false` (cwd frontend); exit 0; `Already up to date`, pnpm 12.26.0; no saved log.
- **C23 build** — S6; required: yes; state: `passed`; `pnpm run build` (cwd frontend); exit 0; TypeScript/Vite 8.2.4 built 16 modules; CSS 3.33 kB, JS 142.78 kB. A temporary 802-line lockfile appeared during verification and was removed; C29 confirms it is absent.
- **C24 JSON contract** — S4; required: yes; state: `passed`; `node -e 'const a=require("node:assert/strict"),fs=require("node:fs"),s=JSON.parse(fs.readFileSync("src/theme/aurora-theme.schema.json","utf8")),e=JSON.parse(fs.readFileSync("src/theme/aurora-theme.example.json","utf8")),p=s.properties,c=p.overrides.properties;a.equal(s.additionalProperties,false);a.deepEqual(s.required,["schemaVersion"]);a.equal(p.schemaVersion.const,1);a.deepEqual(p.mode.enum,["system","light","dark"]);a.equal(p.mode.default,"system");a.equal(p.overrides.additionalProperties,false);a.equal(e.schemaVersion,1);a.equal(e.mode,"system");for(const [k,v] of Object.entries(e.overrides)){a(Object.hasOwn(c,k));a.match(v,/^#[0-9a-fA-F]{6}$/)}a.equal(Object.keys(c).length,15);a(!Object.hasOwn(c,"custom-css"));console.log("PASS: strict schema v1 and example; Aurora/system defaults; 15 allowlisted hex colors; unknown CSS fields rejected structurally.")'`; exit 0; strict v1/defaults, closed objects, 15 allowlisted hex colors.
- **C25 contrast** — S3; required: yes; state: `passed`; `node -e 'const fs=require("node:fs"),css=fs.readFileSync("src/App.css","utf8"),t=Object.fromEntries([...css.matchAll(/--(color-[\w-]+):\s*(#[0-9a-fA-F]{6})/g)].map(([,k,v])=>[k,v])),lum=h=>{const c=h.slice(1).match(/../g).map(x=>parseInt(x,16)/255).map(v=>v<=.04045?v/12.92:((v+.055)/1.055)**2.4);return .2126*c[0]+.7152*c[1]+.0722*c[2]},ratio=(a,b)=>{const [x,y]=[lum(a),lum(b)].sort((m,n)=>n-m);return (x+.05)/(y+.05)},pairs=[["text-primary","color-text-primary","color-surface-raised",4.5],["text-secondary","color-text-secondary","color-surface-canvas",4.5],["accent","color-accent","color-surface-canvas",4.5],["on-accent","color-on-accent","color-accent",4.5],["hover","color-on-accent","color-accent-hover",4.5],["error","color-error","color-surface-raised",4.5],["success","color-success","color-surface-raised",4.5],["warning","color-warning","color-surface-raised",4.5],["disabled","color-disabled-text","color-disabled-surface",4.5],["border-raised","color-border","color-surface-raised",3],["border-canvas","color-border","color-surface-canvas",3],["focus-raised","color-focus","color-surface-raised",3],["focus-canvas","color-focus","color-surface-canvas",3]];for(const [n,f,b,min] of pairs){if(!t[f]||!t[b]||ratio(t[f],t[b])<min)throw Error(`${n} contrast failed`)}console.log(`PASS: ${pairs.length}/${pairs.length} text/control pairs meet WCAG thresholds.`)'`; exit 0; `PASS: 13/13 text/control pairs meet WCAG thresholds.`
- **C26 keyboard/accessibility** — S3; required: yes; state: `passed`; `node --input-type=module -e 'const ws=new WebSocket("ws://127.0.0.1:9229/session"),pending=new Map();let n=0;ws.onmessage=({data})=>{const m=JSON.parse(data),p=pending.get(m.id);if(p){pending.delete(m.id);m.type==="error"?p.reject(Error(JSON.stringify(m.error))):p.resolve(m)}};const cmd=(method,params={})=>new Promise((resolve,reject)=>{const id=++n;pending.set(id,{resolve,reject});ws.send(JSON.stringify({id,method,params}))});await new Promise((resolve,reject)=>{ws.addEventListener("open",resolve,{once:true});ws.addEventListener("error",reject,{once:true})});await cmd("session.new",{capabilities:{}});const context=(await cmd("browsingContext.getTree")).result.contexts[0].context,ev=async expression=>JSON.parse((await cmd("script.evaluate",{expression:`JSON.stringify(${expression})`,target:{context},awaitPromise:false,resultOwnership:"none"})).result.result.value),sleep=ms=>new Promise(r=>setTimeout(r,ms)),seen=[];for(let i=0;i<4;i++){await cmd("input.performActions",{context,actions:[{type:"key",id:"kb",actions:[{type:"keyDown",value:"\uE004"},{type:"keyUp",value:"\uE004"}]}]});await sleep(50);seen.push(await ev(`(()=>{const e=document.activeElement;return {id:e.id,text:e.textContent?.trim(),focus:e.matches(":focus-visible"),outline:getComputedStyle(e).outline}})()`))}const fields=await ev(`[...document.querySelectorAll("input")].map(e=>({id:e.id,label:e.labels?.[0]?.textContent,invalid:e.getAttribute("aria-invalid"),described:e.getAttribute("aria-describedby"),disabled:e.disabled}))`);if(seen.map(x=>x.id||x.text).join("|")!=="workspace-name|workspace-error|Acción|Secundaria"||seen.some(x=>!x.focus||!x.outline.includes("rgb(23, 79, 203)"))||fields[1].invalid!=="true"||!fields[1].described||!fields[2].disabled)throw Error(JSON.stringify({seen,fields}));console.log("PASS: Tab order, 3px visible focus, labels, invalid/described-by and native disabled state",JSON.stringify({seen,fields}));ws.close()'`; exit 0; Tab order and four 3px focus rings, labels/ARIA, disabled native input verified.
- **C27 visual preview** — S2,S3; required: yes; state: `passed`; `mkdir -p /tmp/junie-session-261212-205712-1szg/aurora-shot-profile && firefox --headless --new-instance --profile /tmp/junie-session-261212-205712-1szg/aurora-shot-profile --screenshot /tmp/junie-session-261212-205712-1szg/aurora-u02.png --window-size 1280,1000 http://127.0.0.1:4175/`; exit 0; screenshot inspected with fields/states/buttons/footer. [Output](file:///tmp/junie-session-261212-205712-1szg/aurora-u02.png).
- **C28 initial size gate** — S5,S6; required: yes; state: `failed`; command: `node -e 'const fs=require("node:fs"),cp=require("node:child_process"),files=["experiments/studio-wails-poc/frontend/src/components.tsx","experiments/studio-wails-poc/frontend/src/theme/README.md","experiments/studio-wails-poc/frontend/src/theme/aurora-theme.example.json","experiments/studio-wails-poc/frontend/src/theme/aurora-theme.schema.json","pdd/progress/aurora-configurable-tokens-u02.md"],rows=cp.execFileSync("git",["diff","--numstat","origin/develop"],{encoding:"utf8"}).trim().split("\n").map(x=>x.split("\t").slice(0,2).map(Number)),tracked=rows.reduce((n,[a,d])=>n+a+d,0),fresh=files.reduce((n,f)=>{const s=fs.readFileSync(f,"utf8");if(/[ \t]+$/m.test(s))throw Error(`trailing whitespace: ${f}`);return n+s.split(/\r?\n/).filter((line,i,all)=>!(i===all.length-1&&line==="")).length},0),total=tracked+fresh;console.log(`Tracked additions+deletions: ${tracked}; new/PDD lines: ${fresh}; total: ${total}/400.`);if(total>400)process.exit(1)'`; exit 1; output: `Tracked additions+deletions: 102; new/PDD lines: 300; total: 402/400.` The script omitted a generated 802-line untracked lockfile present then; complete snapshot was 1204/400. That file was removed.
- **C29 final size/scope gate** — S5,S6; required: yes; state: `passed`; command: `cd /home/yan2005dris-afk/.pandorx/worktrees/pandorx-harness/aurora-configurable-tokens-u02 && node -e 'const fs=require("node:fs"),cp=require("node:child_process"),files=cp.execFileSync("git",["ls-files","--others","--exclude-standard"],{encoding:"utf8"}).trim().split(/\r?\n/).filter(Boolean),rows=cp.execFileSync("git",["diff","--numstat","origin/develop"],{encoding:"utf8"}).trim().split("\n").map(x=>x.split("\t").slice(0,2).map(Number)),added=rows.reduce((n,[a])=>n+a,0),deleted=rows.reduce((n,[,d])=>n+d,0),fresh=files.reduce((n,f)=>{const s=fs.readFileSync(f,"utf8");if(/[ \t]+$/m.test(s))throw Error(`trailing whitespace: ${f}`);return n+s.split(/\r?\n/).filter((line,i,all)=>!(i===all.length-1&&line==="")).length},0),total=added+deleted+fresh;console.log(`Tracked: ${added} additions + ${deleted} deletions; all ${files.length} untracked files: ${fresh} lines; total ${total}/400.`);console.log(files.join("\n"));if(total>400)process.exit(1)' && git diff --check origin/develop && git status --short --untracked-files=all && test ! -e experiments/studio-wails-poc/frontend/pnpm-lock.yaml`; exit 0; output: `Tracked: 61 additions + 36 deletions; all 5 untracked files: 301 lines; total 398/400.` `git diff --check` clean; only authorized PoC/PDD files listed; no `pnpm-lock.yaml`.

Cada check tiene un único estado. Los comandos se ejecutaron localmente; no se usó CI. C01 es un intento congelado no prescrito (fallido, no requerido); C10 registra la instalación requerida sin lockfile.

- **C00 — Base actualizada** — Specs: S6; requerido: sí; estado: `passed`. `git fetch origin develop` código 0; `git rev-parse HEAD origin/develop FETCH_HEAD && git merge-base --is-ancestor origin/develop HEAD` código 0; las tres referencias devolvieron `451b818a93b7d771869b5caf49f2a7d9be843d4b`. [Salida](#c00-output).
- **C01 — Instalación congelada (no prescrita)** — Specs: S6; requerido: no; estado: `failed`. Comando: `cd experiments/studio-wails-poc/frontend && pnpm install --frozen-lockfile`; código 1. Salida: `ERR_PNPM_FROZEN_LOCKFILE_WITH_OUTDATED_LOCKFILE` / `Cannot update packageManagerDependencies with "frozen-lockfile" because the lockfile is not up to date`. La instrucción vigente prescribe `pnpm install --lockfile=false`; su revalidación requerida consta en C10. [Salida](#c01-output).
- **C02 — Dependencias para build sin lockfile** — Specs: S6; requerido: no; estado: `passed`. Comando: `cd experiments/studio-wails-poc/frontend && pnpm install --no-frozen-lockfile --ignore-scripts --lockfile=false`; código 0; `Already up to date`, sin cambios. No sustituye C01. [Salida](#c02-output).
- **C03 — Build frontend** — Specs: S6; requerido: sí; estado: `passed`. Comando (cwd `experiments/studio-wails-poc/frontend`): `pnpm run build`; código 0; TypeScript y Vite 8.2.4 compilaron 16 módulos; CSS 4.67 kB y JS 143.49 kB (gzip 1.36 kB y 46.92 kB). Se retiró el lockfile temporal generado durante la verificación. [Salida](#c03-output).
- **C04 — Contrato JSON v1** — Specs: S4; requerido: sí; estado: `passed`. Comando de parseo y aserciones estructurales del schema/ejemplo; código 0; JSON válido, `schemaVersion: 1`, objetos cerrados, modos admitidos y 15 tokens hex allowlisted. [Comando y salida](#c04-output).
- **C05 — Contraste WCAG** — Specs: S3; requerido: sí; estado: `passed`. Script Node de luminancia relativa, reejecutado sobre Aurora actual; código 0; 13 pares superaron 4.5:1 para texto o 3:1 para controles/foco; borde sobre canvas 3.49:1. [Comando y salida](#c05-output).
- **C06 — Teclado, foco y semántica** — Specs: S3; requerido: sí; estado: `passed`. Firefox WebDriver BiDi 162; acciones reales `Tab` y lectura del DOM/estilo computado; código 0. Orden: `workspace-name` → `workspace-error` → acción principal → acción secundaria; controles deshabilitados omitidos. Los cuatro destinos informaron `:focus-visible=true` y `rgb(23, 79, 203) solid 3px`; error expuso `aria-invalid=true` y `aria-describedby`. [Comandos, script y salida](#c06-output).
- **C07 — Render visual** — Specs: S2, S3; requerido: sí; estado: `passed`. Comando: `firefox --headless --screenshot /tmp/junie-session-261212-203842-5eey/aurora-theme.png --window-size 1280,1000 http://127.0.0.1:4173/`; código 0; captura actual inspeccionada con Aurora, campos etiquetados, error, disabled y botones. [Captura local](file:///tmp/junie-session-261212-203842-5eey/aurora-theme.png).
- **C08 — Servicio local de la PoC** — Specs: S2; requerido: no; estado: `passed`. Comando: `curl --fail --silent --show-error --output /dev/null --write-out 'HTTP %{http_code}; content-type %{content_type}\n' http://127.0.0.1:4173/`; código 0; `HTTP 200; content-type text/html`. [Salida](#c08-output).
- **C09 — Higiene, alcance y límite de diff (snapshot previo al recorte)** — Specs: S5, S6; requerido: sí; estado: `passed`. La medición de 579 líneas corresponde al snapshot previo a la reanudación; el gate final está en C21. En ese snapshot: `git diff --check` limpio, rutas autorizadas y lockfile ausente. [Salida histórica](#c09-output).

### C00 output

`git fetch origin develop` devolvió: `From https://github.com/yan2005dris-afk/pandorx-harness` y `develop -> FETCH_HEAD`. `git rev-parse HEAD origin/develop FETCH_HEAD` devolvió el mismo hash tres veces: `451b818a93b7d771869b5caf49f2a7d9be843d4b`; `git merge-base --is-ancestor origin/develop HEAD` devolvió código 0.

### C01 output

```text
Error: ERR_PNPM_FROZEN_LOCKFILE_WITH_OUTDATED_LOCKFILE

  × resolve package manager dependencies
  ╰─▶ Cannot update packageManagerDependencies with "frozen-lockfile" because the lockfile is not up to date
```

### C02 output

```text
Already up to date
Done in 16ms using pnpm v12.26.0
```

### C03 output

```text
Already up to date
✓ Lockfile passes supply-chain policies
· Lockfile is up to date, resolution step is skipped

Done in 115ms using pnpm v12.26.0
$ tsc && vite build --mode production
vite v8.2.4 building client environment for production...
transforming...
✓ 16 modules transformed.
rendering chunks...
computing gzip size...
dist/index.html                   0.47 kB │ gzip:  0.31 kB
dist/assets/index-DaVBkhyJ.css    4.67 kB │ gzip:  1.36 kB
dist/assets/index-muRnQXYg.js   143.49 kB │ gzip: 46.92 kB

✓ built in 100ms
```

### C04 output

```sh
node -e 'const assert=require("node:assert/strict");const fs=require("node:fs");const schema=JSON.parse(fs.readFileSync("src/theme/aurora-theme.schema.json","utf8"));const sample=JSON.parse(fs.readFileSync("src/theme/aurora-theme.example.json","utf8"));assert.equal(schema.properties.schemaVersion.const,1);assert.equal(schema.additionalProperties,false);assert.equal(schema.properties.overrides.additionalProperties,false);const allowed=Object.keys(schema.properties.overrides.properties);assert(sample.schemaVersion===1&&["system","light","dark"].includes(sample.mode));for(const [key,value] of Object.entries(sample.overrides))assert(allowed.includes(key)&&/^#[0-9a-fA-F]{6}$/.test(value));assert(!allowed.includes("custom-css"));assert.equal(schema.properties.overrides.properties["color-accent"].$ref,"#/$defs/hexColor");console.log(`Schema and example parse; version 1, closed top-level/override objects, ${allowed.length} allowlisted color tokens, and hex values verified.`)'
```

Exit code 0; output: `Schema and example parse; version 1, closed top-level/override objects, 15 allowlisted color tokens, and hex values verified.`

### C05 output

Command:

```sh
node -e 'const c={primary:"#1c2738",raised:"#ffffff",secondary:"#4b5a70",canvas:"#f5f7fb",accent:"#2e5298",hover:"#243f75",onAccent:"#ffffff",error:"#b42318",success:"#067647",warning:"#854d0e",disabled:"#475569",disabledSurface:"#e8edf4",border:"#77859a",focus:"#174fcb"};const lum=h=>{const a=h.slice(1).match(/../g).map(x=>parseInt(x,16)/255).map(v=>v<=.04045?v/12.92:((v+.055)/1.055)**2.4);return .2126*a[0]+.7152*a[1]+.0722*a[2]};const ratio=(a,b)=>{const [x,y]=[lum(a),lum(b)].sort((m,n)=>n-m);return (x+.05)/(y+.05)};const pairs=[["primary on raised",c.primary,c.raised,4.5],["secondary on canvas",c.secondary,c.canvas,4.5],["accent on canvas",c.accent,c.canvas,4.5],["on-accent on accent",c.onAccent,c.accent,4.5],["on-accent on accent hover",c.onAccent,c.hover,4.5],["error on raised",c.error,c.raised,4.5],["success on raised",c.success,c.raised,4.5],["warning on raised",c.warning,c.raised,4.5],["disabled text on disabled surface",c.disabled,c.disabledSurface,4.5],["border on raised",c.border,c.raised,3],["border on canvas",c.border,c.canvas,3],["focus on raised",c.focus,c.raised,3],["focus on canvas",c.focus,c.canvas,3]];let failed=false;for(const [name,fg,bg,min] of pairs){const value=ratio(fg,bg);const pass=value>=min;failed ||= !pass;console.log(`${name}: ${value.toFixed(2)}:1 (min ${min}:1) ${pass?"PASS":"FAIL"}`)}if(failed)process.exit(1)'
```

Exit code 0; 13 pairs passed. Output:

```text
primary on raised: 15.04:1 (min 4.5:1) PASS
secondary on canvas: 6.54:1 (min 4.5:1) PASS
accent on canvas: 7.05:1 (min 4.5:1) PASS
on-accent on accent: 7.56:1 (min 4.5:1) PASS
on-accent on accent hover: 10.28:1 (min 4.5:1) PASS
error on raised: 6.57:1 (min 4.5:1) PASS
success on raised: 5.69:1 (min 4.5:1) PASS
warning on raised: 6.85:1 (min 4.5:1) PASS
disabled text on disabled surface: 6.44:1 (min 4.5:1) PASS
border on raised: 3.75:1 (min 3:1) PASS
border on canvas: 3.49:1 (min 3:1) PASS
focus on raised: 6.96:1 (min 3:1) PASS
focus on canvas: 6.49:1 (min 3:1) PASS
```

### C06 output

Commands: `python3 -m http.server 4173 --bind 127.0.0.1 --directory dist`; `firefox --headless --new-instance --profile /tmp/junie-session-261212-202423-1ixo/firefox-profile --remote-debugging-port 9229 http://127.0.0.1:4173/`; then:

```sh
node --input-type=module <<'NODE'
const ws = new WebSocket('ws://127.0.0.1:9229/session')
const pending = new Map()
let commandId = 0
ws.addEventListener('message', ({ data }) => {
  const message = JSON.parse(data)
  const handlers = pending.get(message.id)
  if (!handlers) return
  pending.delete(message.id)
  if (message.type === 'error') handlers.reject(new Error(JSON.stringify(message.error)))
  else handlers.resolve(message)
})
const command = (method, params = {}) => new Promise((resolve, reject) => {
  const id = ++commandId
  pending.set(id, { resolve, reject })
  ws.send(JSON.stringify({ id, method, params }))
  setTimeout(() => {
    if (pending.delete(id)) reject(new Error(`Timeout: ${method}`))
  }, 10000)
})
const sleep = ms => new Promise(resolve => setTimeout(resolve, ms))
try {
  await new Promise((resolve, reject) => {
    ws.addEventListener('open', resolve, { once: true })
    ws.addEventListener('error', reject, { once: true })
  })
  const session = await command('session.new', { capabilities: {} })
  console.log(`Session: ${JSON.stringify(session.result)}`)
  const tree = await command('browsingContext.getTree')
  const context = tree.result.contexts[0].context
  console.log(`Context: ${context}`)
  const evaluate = async expression => {
    const response = await command('script.evaluate', {
      expression,
      target: { context },
      awaitPromise: false,
      resultOwnership: 'none',
    })
    return response.result.result.value
  }
  for (let index = 1; index <= 5; index += 1) {
    await command('input.performActions', {
      context,
      actions: [{ type: 'key', id: 'keyboard', actions: [
        { type: 'keyDown', value: '\uE004' },
        { type: 'keyUp', value: '\uE004' },
      ] }],
    })
    await sleep(50)
    const state = await evaluate(`JSON.stringify((()=>{const el=document.activeElement;return {tag:el.tagName,id:el.id,label:el.labels?.[0]?.textContent??el.textContent?.trim(),focusVisible:el.matches(':focus-visible'),outline:getComputedStyle(el).outline,disabled:el.disabled===true}})())`)
    console.log(`Tab ${index}: ${state}`)
  }
  const fields = await evaluate(`JSON.stringify([...document.querySelectorAll('input')].map(el=>({id:el.id,invalid:el.getAttribute('aria-invalid'),describedBy:el.getAttribute('aria-describedby'),disabled:el.disabled,label:el.labels?.[0]?.textContent})))`)
  console.log(`Field semantics: ${fields}`)
} finally {
  ws.close()
}
NODE
```

Exit code 0. Firefox 162.0 Linux. Tab 1–4 focused `workspace-name`, `workspace-error`, `Acción principal`, `Acción secundaria`; every one had `focusVisible:true` and `outline:"rgb(23, 79, 203) solid 3px"`. Tab 5 returned to `BODY`. `workspace-error` had `invalid:"true"` and `describedBy:"workspace-error-message"`; `workspace-disabled` had `disabled:true`.

### C08 output

```text
HTTP 200; content-type text/html
```

### C09 output

Command:

```sh
cd ../../../ && git diff --check origin/develop && node -e 'const fs=require("node:fs"),cp=require("node:child_process");const files=["experiments/studio-wails-poc/frontend/src/components.tsx","experiments/studio-wails-poc/frontend/src/theme/README.md","experiments/studio-wails-poc/frontend/src/theme/aurora-theme.example.json","experiments/studio-wails-poc/frontend/src/theme/aurora-theme.schema.json","pdd/progress/aurora-configurable-tokens-u02.md"];const rows=cp.execFileSync("git",["diff","--numstat","origin/develop"],{encoding:"utf8"}).trim().split("\n").map(x=>x.split("\t").slice(0,2).map(Number));const trackedAdded=rows.reduce((n,r)=>n+r[0],0),trackedDeleted=rows.reduce((n,r)=>n+r[1],0);let newLines=0;for(const f of files){const text=fs.readFileSync(f,"utf8");if(/[ \t]+$/m.test(text))throw Error(f+": trailing whitespace");newLines+=text.split(/\r?\n/).filter((line,index,all)=>!(index===all.length-1&&line==="")).length}const total=trackedAdded+trackedDeleted+newLines;console.log(`Tracked diff: ${trackedAdded} additions + ${trackedDeleted} deletions = ${trackedAdded+trackedDeleted}; new files: ${newLines} lines; combined diff: ${total}/600.`);if(total>600)process.exit(1)' && test ! -e experiments/studio-wails-poc/frontend/pnpm-lock.yaml && printf 'frontend pnpm-lock.yaml absent\n' && git status --short --untracked-files=all
```

Exit code 0. Output: `Tracked diff: 241 additions + 37 deletions = 278; new files: 301 lines; combined diff: 579/600.` `git diff --check` limpio, cinco archivos nuevos sin trailing whitespace, lockfile ausente. El estado enumera únicamente App.css, App.tsx, components.tsx, tres archivos theme y este PDD. El pnpm-lock temporal de build se eliminó.

### Revalidación en el worktree (2026-12-12)
- **C10 — Instalación prescrita** — Specs: S6; requerido: sí; estado: `passed`. Comando (cwd frontend): `pnpm install --lockfile=false`; código 0; `Already up to date`; pnpm v12.26.0.
- **C11 — Build reejecutado** — Specs: S6; requerido: sí; estado: `passed`. Comando (cwd frontend): `pnpm run build`; código 0; `tsc`, Vite 8.2.4, 16 módulos; CSS 4.67 kB y JS 143.49 kB.
- **C12 — Teclado, foco y semántica reejecutados** — Specs: S3; requerido: sí; estado: `passed`. Comando exacto en el bloque; código 0; Tab recorrió los dos campos y dos botones habilitados, foco visible `rgb(23, 79, 203) solid 3px`; etiquetas, `aria-invalid`, `aria-describedby` y disabled nativo verificados.

```sh
node --input-type=module -e 'const ws=new WebSocket("ws://127.0.0.1:9230/session"),pending=new Map();let next=0;ws.addEventListener("message",({data})=>{const m=JSON.parse(data),p=pending.get(m.id);if(!p)return;pending.delete(m.id);m.type==="error"?p.reject(Error(JSON.stringify(m.error))):p.resolve(m)});const cmd=(method,params={})=>new Promise((resolve,reject)=>{const id=++next;pending.set(id,{resolve,reject});ws.send(JSON.stringify({id,method,params}));setTimeout(()=>{if(pending.delete(id))reject(Error("timeout "+method))},10000)});const sleep=ms=>new Promise(r=>setTimeout(r,ms));try{await new Promise((resolve,reject)=>{ws.addEventListener("open",resolve,{once:true});ws.addEventListener("error",reject,{once:true})});await cmd("session.new",{capabilities:{}});const context=(await cmd("browsingContext.getTree")).result.contexts[0].context;const evaluate=async expression=>(await cmd("script.evaluate",{expression,target:{context},awaitPromise:false,resultOwnership:"none"})).result.result.value;const rows=[];for(let i=0;i<4;i++){await cmd("input.performActions",{context,actions:[{type:"key",id:"keyboard",actions:[{type:"keyDown",value:"\uE004"},{type:"keyUp",value:"\uE004"}]}]});await sleep(50);rows.push(JSON.parse(await evaluate("JSON.stringify((()=>{const el=document.activeElement;return {tag:el.tagName,id:el.id,label:el.labels?.[0]?.textContent?.trim()??el.textContent?.trim(),focusVisible:el.matches(\":focus-visible\"),outline:getComputedStyle(el).outline}})())")))}const expected=["workspace-name","workspace-error","Acción principal","Acción secundaria"];if(JSON.stringify(rows.map(x=>x.id||x.label))!==JSON.stringify(expected))throw Error("Unexpected Tab order: "+JSON.stringify(rows));if(rows.some(x=>!x.focusVisible||!x.outline.includes("rgb(23, 79, 203)")||!x.outline.includes("solid 3px")))throw Error("Focus indicator missing: "+JSON.stringify(rows));const fields=JSON.parse(await evaluate("JSON.stringify([...document.querySelectorAll(\"input\")].map(el=>({id:el.id,label:el.labels?.[0]?.textContent?.trim(),invalid:el.getAttribute(\"aria-invalid\"),describedBy:el.getAttribute(\"aria-describedby\"),disabled:el.disabled})))"));const invalid=fields.find(x=>x.id==="workspace-error");if(invalid?.invalid!=="true"||invalid.describedBy!=="workspace-error-message"||fields.find(x=>x.id==="workspace-disabled")?.disabled!==true)throw Error("Field semantics mismatch: "+JSON.stringify(fields));console.log("Tab order: "+rows.map(x=>x.id||x.label).join(" -> "));console.log("All four enabled stops: :focus-visible=true; outline="+rows[0].outline);console.log("Field semantics: "+JSON.stringify(fields));console.log("Keyboard/focus and accessible label/error/disabled checks passed.")}catch(error){console.error(error);process.exitCode=1}finally{ws.close()}'
```

- **C13 — Captura visual actual** — Specs: S2, S3; requerido: sí; estado: `passed`. Comando: `firefox --headless --screenshot /tmp/junie-session-261212-203842-5eey/aurora-theme.png --window-size 1280,1000 http://127.0.0.1:4173/`; código 0; captura inspeccionada con Aurora, campos, error, disabled y botones. [Captura](file:///tmp/junie-session-261212-203842-5eey/aurora-theme.png).

### Revalidación de la reanudación (2026-12-12)

- **C14 — Instalación prescrita** — Specs: S6; requerido: sí; estado: `passed`. Comando (cwd frontend): `cd experiments/studio-wails-poc/frontend && pnpm install --lockfile=false`; código 0; `Already up to date`, pnpm 12.26.0.
- **C15 — Build tras simplificar el showcase** — Specs: S6; requerido: sí; estado: `passed`. Comando (cwd frontend): `pnpm run build`; código 0; TypeScript y Vite 8.2.4 compilaron 16 módulos; CSS 3.84 kB y JS 143.03 kB. Se retiró el `pnpm-lock.yaml` temporal; C21 verifica ausencia.
- **C16 — Contrato JSON v1** — Specs: S4; requerido: sí; estado: `passed`. Comando (cwd frontend): `node -e 'const a=require("node:assert/strict"),fs=require("node:fs"),s=JSON.parse(fs.readFileSync("src/theme/aurora-theme.schema.json","utf8")),e=JSON.parse(fs.readFileSync("src/theme/aurora-theme.example.json","utf8")),p=s.properties,colors=p.overrides.properties;a.equal(s.additionalProperties,false);a.equal(p.schemaVersion.const,1);a.deepEqual(p.mode.enum,["system","light","dark"]);a.equal(p.mode.default,"system");a.equal(p.overrides.additionalProperties,false);a.equal(e.schemaVersion,1);a(p.mode.enum.includes(e.mode));for(const [k,v] of Object.entries(e.overrides)){a(Object.hasOwn(colors,k));a.match(v,/^#[0-9a-fA-F]{6}$/)}a(!Object.hasOwn(colors,"custom-css"));a.equal(Object.keys(colors).length,15);console.log("PASS: schema/example JSON valid; version 1, mode defaults and enum, closed objects, 15 allowlisted hex color tokens; arbitrary CSS excluded.")'`; código 0; schema y ejemplo válidos, objetos cerrados y 15 colores hex permitidos.
- **C17 — Contraste WCAG de tokens** — Specs: S3; requerido: sí; estado: `passed`. Comando (cwd frontend): `node -e 'const fs=require("node:fs"),css=fs.readFileSync("src/App.css","utf8"),t=Object.fromEntries([...css.matchAll(/--(color-[\w-]+):\s*(#[0-9a-fA-F]{6})/g)].map(([,k,v])=>[k,v])),lum=h=>{const c=h.slice(1).match(/../g).map(x=>parseInt(x,16)/255).map(v=>v<=.04045?v/12.92:((v+.055)/1.055)**2.4);return .2126*c[0]+.7152*c[1]+.0722*c[2]},ratio=(a,b)=>{const [x,y]=[lum(a),lum(b)].sort((m,n)=>n-m);return (x+.05)/(y+.05)},pairs=[["primary/raised","color-text-primary","color-surface-raised",4.5],["secondary/canvas","color-text-secondary","color-surface-canvas",4.5],["accent/canvas","color-accent","color-surface-canvas",4.5],["on-accent/accent","color-on-accent","color-accent",4.5],["on-accent/hover","color-on-accent","color-accent-hover",4.5],["error/raised","color-error","color-surface-raised",4.5],["success/raised","color-success","color-surface-raised",4.5],["warning/raised","color-warning","color-surface-raised",4.5],["disabled/disabled-surface","color-disabled-text","color-disabled-surface",4.5],["border/raised","color-border","color-surface-raised",3],["border/canvas","color-border","color-surface-canvas",3],["focus/raised","color-focus","color-surface-raised",3],["focus/canvas","color-focus","color-surface-canvas",3]];for(const [name,fg,bg,min] of pairs){if(!t[fg]||!t[bg])throw Error(`missing token: ${fg} or ${bg}`);const value=ratio(t[fg],t[bg]);console.log(`${name}: ${value.toFixed(2)}:1 (min ${min}:1)`);if(value<min)process.exitCode=1}console.log(`PASS: ${pairs.length} text/control contrast pairs.`)'`; código 0; 13/13 pares pasan: texto ≥5.69:1, bordes ≥3.49:1 y foco ≥6.49:1. Un primer comando de medición falló en el script antes de evaluar colores; se corrigió el escape y este es el resultado verificado.
- **C18 — Respuesta HTTP del preview** — Specs: S2; requerido: no; estado: `passed`. Comando: `curl --fail --silent --show-error --output /dev/null --write-out 'HTTP %{http_code}; content-type %{content_type}\n' http://127.0.0.1:4174/`; código 0; `HTTP 200; content-type text/html`.
- **C19 — Teclado, foco y semántica** — Specs: S3; requerido: sí; estado: `passed`. Comando (cwd frontend): `node --input-type=module -e 'const ws=new WebSocket("ws://127.0.0.1:9367/session"),pending=new Map();let id=0;ws.addEventListener("message",({data})=>{const m=JSON.parse(data),p=pending.get(m.id);if(p){pending.delete(m.id);m.type==="error"?p.reject(Error(`${p.method}: ${JSON.stringify(m.error)}`)):p.resolve(m)}});const cmd=(method,params={})=>new Promise((resolve,reject)=>{const n=++id;pending.set(n,{resolve,reject,method});ws.send(JSON.stringify({id:n,method,params}));setTimeout(()=>{if(pending.delete(n))reject(Error(`Timeout: ${method}`))},8000)});ws.addEventListener("open",async()=>{try{await cmd("session.new",{capabilities:{}});const tree=await cmd("browsingContext.getTree"),context=tree.result.contexts[0].context;for(let i=1;i<=5;i++){await cmd("input.performActions",{context,actions:[{type:"key",id:"keyboard",actions:[{type:"keyDown",value:"\uE004"},{type:"keyUp",value:"\uE004"}]}]});await new Promise(r=>setTimeout(r,50));const result=await cmd("script.evaluate",{expression:"JSON.stringify((()=>{const el=document.activeElement;return {tag:el.tagName,id:el.id,label:el.labels?.[0]?.textContent??el.textContent?.trim(),focusVisible:el.matches(\u0027:focus-visible\u0027),outline:getComputedStyle(el).outline,disabled:el.disabled===true}})())",target:{context},awaitPromise:false,resultOwnership:"none"});console.log(`Tab ${i}: ${result.result.result.value}`)}const fields=await cmd("script.evaluate",{expression:"JSON.stringify([...document.querySelectorAll(\u0027input\u0027)].map(el=>({id:el.id,label:el.labels?.[0]?.textContent,invalid:el.getAttribute(\u0027aria-invalid\u0027),describedBy:el.getAttribute(\u0027aria-describedby\u0027),disabled:el.disabled})))",target:{context},awaitPromise:false,resultOwnership:"none"});console.log(`Fields: ${fields.result.result.value}`)}catch(e){console.error(e);process.exitCode=1}finally{ws.close()}})'`; código 0; Tab enfocó `workspace-name`, `workspace-error` y dos botones habilitados con `:focus-visible=true` y outline `rgb(23, 79, 203) solid 3px`; el quinto Tab llegó a BODY; el control disabled no recibe foco; el error tiene `aria-invalid=true` y `aria-describedby=workspace-error-message`.
- **C20 — Revisión visual** — Specs: S2, S3; requerido: sí; estado: `passed`. Comando: `mkdir -p /tmp/junie-session-261212-204818-12jo/firefox-profile-shot && firefox --headless --new-instance --profile /tmp/junie-session-261212-204818-12jo/firefox-profile-shot --screenshot /tmp/junie-session-261212-204818-12jo/aurora-theme.png --window-size 1280,1000 http://127.0.0.1:4174/`; código 0; captura inspeccionada con Aurora y los estados de campo/acción. [Captura](file:///tmp/junie-session-261212-204818-12jo/aurora-theme.png).
- **C21 — Higiene, alcance, lockfile y gate** — Specs: S5, S6; requerido: sí; estado: `passed`. Comando: `git diff --check origin/develop && node -e 'const a=require("node:assert/strict"),fs=require("node:fs"),cp=require("node:child_process"),tracked=cp.execFileSync("git",["diff","--numstat","origin/develop"],{encoding:"utf8"}).trim().split(/\r?\n/).reduce((n,l)=>{const [x,y]=l.split("\t");return n+Number(x)+Number(y)},0),sources=["experiments/studio-wails-poc/frontend/src/components.tsx","experiments/studio-wails-poc/frontend/src/theme/README.md","experiments/studio-wails-poc/frontend/src/theme/aurora-theme.example.json","experiments/studio-wails-poc/frontend/src/theme/aurora-theme.schema.json"],pdd="pdd/progress/aurora-configurable-tokens-u02.md",lines=f=>{const t=fs.readFileSync(f,"utf8");if(/[ \t]+$/m.test(t))throw Error(`${f}: trailing whitespace`);return t.split(/\r?\n/).filter((x,i,all)=>!(i===all.length-1&&x==="")).length},code=tracked+sources.reduce((n,f)=>n+lines(f),0),total=code+lines(pdd),allowed=new Set(["experiments/studio-wails-poc/frontend/src/App.css","experiments/studio-wails-poc/frontend/src/App.tsx",...sources,pdd]),changed=cp.execFileSync("git",["status","--short","--untracked-files=all"],{encoding:"utf8"}).trimEnd().split(/\r?\n/).filter(Boolean).map(l=>l.slice(3));a(changed.every(f=>allowed.has(f)),`unexpected paths: ${changed.filter(f=>!allowed.has(f))}`);a(code<=400,`implementation ${code}>400`);a(total<=600,`combined diff ${total}>600`);a(!fs.existsSync("experiments/studio-wails-poc/frontend/pnpm-lock.yaml"),"unexpected pnpm lockfile");console.log(`Tracked code diff=${tracked}; new source/doc files=${code-tracked}; implementation=${code}/400; PDD=${lines(pdd)}; combined=${total}/600; only authorized paths; frontend pnpm-lock.yaml absent.`)'`; código 0; `Tracked code diff=230; new source/doc files=112; implementation=342/400; PDD=200; combined=542/600; only authorized paths; frontend pnpm-lock.yaml absent.` La primera ejecución del validador terminó con código 1 por un `trim()` que quitó el primer carácter del primer path; corregí el parser y el comando arriba pasó.