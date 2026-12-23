[English](README.md)

# skillhub

skillhub te muestra qué skills tienen tus agentes de IA y te deja revisar cada cambio antes de
aplicarlo, sin recorrer a mano la carpeta de cada agente.

Una *skill* es una carpeta con instrucciones para un agente (un archivo `SKILL.md`) y, a veces, scripts u
otros archivos que el agente usa para una tarea. Si instalaste skills para Claude Code, Codex, OpenCode,
Pi u otro de los más de 70 agentes que skillhub reconoce (Gemini CLI, GitHub Copilot y Cursor, entre
otros), skillhub las reúne en un solo inventario y te dice qué agentes ven cada una.

Es una app de terminal, con una interfaz interactiva y una línea de comandos. Con ella puedes:

- ver tus skills y filtrarlas por agente;
- encontrar enlaces rotos y copias duplicadas, y repararlos;
- revisar las actualizaciones publicadas en GitHub o en sitios web y aplicar solo las que apruebes;
- instalar, activar, desactivar, enlazar y eliminar skills, con el plan a la vista y la opción de
  deshacer.

skillhub nunca cambia tus skills por su cuenta: ni la revisión de actualizaciones ni la revisión en
segundo plano aplican nada. Qué pide confirmación y qué se puede deshacer está en
[Aprobación, deshacer y recuperar](#aprobación-deshacer-y-recuperar).

*Así se ve la pestaña Skills, por temas (ejemplo recortado, con datos de prueba):*

```text
skillhub   1 Skills (17)  2 Actualizar  3 Instalar  4 Salud (26)   h historial • c ajustes
17 skills · 12 activas · 5 desactivadas · 0 con actualización · 11 con problemas
╭─────────────────────────────────────────╮╭───────────────────────────────────────────────────────╮
│ Skills (17)                             ││ tui-design                                            │
│ ── Globales (14) ──                     ││ Para qué sirve: designing terminal user interfaces,   │
│ ▾ Diseño e interfaz (2)                 ││ creating TUI layouts, choosing TUI color schemes      │
│   ● bubbletea-code-review  Reviews B…   ││ Tema: Diseño e interfaz                               │
│   ● tui-design             designing…   ││                                                       │
│ ▸ Seguridad (2)                         ││ En skillhub: activa                                   │
│ ▾ Otra (3)                              ││ Disponible en: Claude Code, Codex y Pi                │
│   ● grill-me               grill-me     ││ Origen: owner/tui-design                              │
│   ⚠ humanizer              own copy     ││ Actividad en skillhub: sin actividad registrada       │
│ ── Proyecto actual (3) ──               ││                                                       │
│ ▾ Pruebas (1)                           ││ [x] Ignorar   [enter] Ver todo                        │
│   ● go-testing             Go tests, …  ││                                                       │
│ ▸ Seguridad (2)                         ││ Descripción original: Use this skill when designing…  │
╰─────────────────────────────────────────╯╰───────────────────────────────────────────────────────╯
d desactivar • e eliminar • l elegir agentes • enter ver todo • v ver SKILL.md • x ignorar • /
buscar • f filtrar • g ver por agente • w ver como lista • ? ayuda • q salir
```

## Instalar y probar

### Usar un binario publicado

Cuando haya una versión publicada, descarga desde [GitHub Releases](https://github.com/Deca2242/skillhub/releases)
el archivo `.tar.gz` de tu arquitectura y el `checksums.txt` de la misma versión. No necesitas Go.
Guarda solo esos dos archivos en una carpeta vacía y, desde allí, verifica la suma antes de extraer
el binario:

```bash
sha256sum --check --ignore-missing checksums.txt
```

Continúa solo si el archivo descargado figura como verificado. Este ejemplo es para Linux en
`amd64` (x86-64); en `arm64` (AArch64), usa `skillhub_linux_arm64.tar.gz`.

```bash
tar -xzf skillhub_linux_amd64.tar.gz skillhub
install -Dm 0755 skillhub "$HOME/.local/bin/skillhub"
```

### Instalar con `go install` o compilar desde el código fuente

Necesitas Go 1.27. Para instalar directamente desde GitHub:

```bash
go install github.com/Deca2242/skillhub/cmd/skillhub@latest
```

O bien clona el repositorio y compila desde su carpeta raíz:

```bash
go build -o bin/skillhub ./cmd/skillhub
install -Dm 0755 bin/skillhub "$HOME/.local/bin/skillhub"
```

### Comprobar la instalación

Con `$HOME/.local/bin` en tu `PATH`, ejecuta:

```bash
skillhub --version
skillhub scan
```

`--version` muestra la versión y, si están disponibles, el commit y su fecha. Una compilación
local sin versión publicada muestra `dev`. Si no copiaste el binario al `PATH`, usa su ruta,
por ejemplo `./bin/skillhub` al compilar desde el código fuente.

`scan` lista tus skills sin instalar ni cambiar nada. Para empezar no hace falta configurar nada más: ni
`gh`, ni el catálogo, ni la revisión en segundo plano.

### Tres recorridos que no cambian nada

1. **Ver qué skills tienes.** Ejecuta `skillhub` en una terminal: se abre la interfaz interactiva, y su
   pestaña Skills las muestra organizadas por tema (Diseño e interfaz, Seguridad, Pruebas…), con una
   línea que dice para qué sirve cada una; `w` las pasa a una lista plana con su estado y los agentes que
   las ven. `skillhub skills list --by-theme` hace lo mismo en la línea de comandos y `skillhub scan` da
   el inventario en una tabla (`--json` para scripts).
2. **Filtrar por agente.** En la pestaña Skills, `g` elige un agente y deja solo las skills que ese
   agente ve; `f` filtra por estado.
3. **Entender un problema.** La pestaña Salud (`4`) explica cada hallazgo (enlaces rotos, duplicados,
   copias que difieren, skills que un agente sigue viendo aunque estén desactivadas) y qué reparación
   propone. Nada se repara sin tu confirmación. Desde la línea de comandos: `skillhub doctor`.

En la interfaz, `?` muestra las teclas de la pestaña en la que estás y `q` sale. Cada comando tiene su
ayuda con `--help`.

## Qué puedes hacer

| Quieres… | En la interfaz interactiva | En la línea de comandos |
|---|---|---|
| Ver tus skills por tema y para qué sirve cada una | pestaña **1 Skills**: se abre por temas; `espacio` pliega un tema y `w` cambia a la lista plana | `skillhub skills list --by-theme` y `skillhub skills list --theme <id>` |
| Corregir en qué temas va una skill | pestaña **1 Skills**: `t` abre las casillas de los temas (`espacio` marca, `enter` guarda, `a` vuelve a automático) | `skillhub skills themes <skill> --set design,security` o `--auto` |
| Tener una línea «para qué sirve» escrita por IA (opcional, apagado por defecto) | pestaña **1 Skills**: `s` resume la skill elegida y `n` todas; solo se ofrece una vez configurado | `skillhub skills summarize <skill>` o `--all` |
| Ver tus skills y qué agentes las ven | pestaña **1 Skills**: `g` filtra por agente, `f` por estado y `/` busca | `skillhub scan` y `skillhub skills show <skill>` |
| Saber si hay actualizaciones y aplicarlas | pestaña **2 Actualizar**: `enter` muestra los cambios y `a` aplica; `r` revisa ahora | `skillhub check` y `skillhub updates` |
| Instalar, activar, desactivar, enlazar o eliminar una skill | pestaña **1 Skills** (`d` desactiva, `a` activa, `e` elimina, `l` elige agentes) y pestaña **3 Instalar** | `skillhub skills` |
| Encontrar y reparar enlaces rotos y duplicados | pestaña **4 Salud**: `enter` muestra cómo repararlo | `skillhub doctor` y `skillhub doctor fix` |
| Buscar skills en skills.sh, el catálogo público | `3 Instalar`: populares por tema (`t`) y búsqueda con `/` | `skillhub skills search` y `skillhub skills popular [--theme tema]` |
| Traer skills de otro proyecto o de tus skills globales a este proyecto | pestaña **3 Instalar**, dentro de un proyecto: `p` pregunta el origen, marcas skills o temas enteros y `enter` muestra el plan | `skillhub project copy --from <ruta\|global>` |
| Traer skills globales del lock de `npx skills` de otra máquina | pestaña **3 Instalar**: escribe la ruta del lock en el campo de origen | `skillhub skills install --from-lock <ruta>` |
| Ver cuánto contexto cargan tus skills (estimado) | pestaña **1 Skills**: `y` ordena por peso; `g` muestra el total de cada agente | `skillhub skills list --sort weight` y `skillhub skills weight` |
| Detectar skills globales con un propósito parecido | pestaña **1 Skills**: `f` filtra las parecidas; el panel explica el motivo | `skillhub skills similar` |
| Ver lo que se hizo y deshacerlo | `h` abre el Historial; `z` deshace lo último | `skillhub history` y `skillhub undo` |
| Recibir un aviso cuando haya actualizaciones | `c` abre los Ajustes, que dicen si está activa | `skillhub background enable` (opcional) |

### Ejemplo: consultar el detalle de una skill

```bash
skillhub skills show agent-browser         # para qué sirve, tema, estado, agentes que la ven y por qué, origen y actividad
skillhub skills show agent-browser --json  # lo mismo en JSON, sin escapar
```

### Ejemplo: ver las skills por tema

```bash
skillhub skills list                       # todas, por nombre, con una línea que dice para qué sirve cada una
skillhub skills list --by-theme            # agrupadas por tema; los temas con más skills primero y «Otra» al final
skillhub skills list --theme security      # solo las del tema security
```

Los temas son una lista fija: `design`, `architecture`, `code-quality`, `testing`, `security`,
`docs-writing`, `git-workflow`, `devops`, `data-ai`, `media`, `agent-tools`, `research` y `other`. La app
los deduce sola, con reglas fijas, a partir del nombre, la descripción y los títulos del `SKILL.md`: no
usa IA ni red, y una skill puede quedar en dos temas, en cuyo caso aparece en los dos. La línea «para qué
sirve» es la descripción de la skill sin los prefijos dirigidos al agente («Trigger:», «Use when»…),
recortada a su primera oración; la descripción original sigue entera en el detalle. Un id de tema que no
existe da un error que lista los válidos.

Si las reglas se equivocan, tú decides: `skillhub skills themes <skill> --set design,security` fija los temas
de una skill (al menos uno) y `skillhub skills themes <skill> --auto` borra tu corrección y vuelve a los
automáticos. Tu elección manda siempre, aunque la skill se actualice o cambien las reglas. Si el contenido de la
skill cambió desde que la guardaste, se sigue mostrando con la nota «puede estar desactualizado» y nunca se
borra sola; guardarla otra vez quita la nota. Se guarda en `insights.json`, en el directorio de estado de
skillhub (junto a `state.json`, nunca en el proyecto), con escritura atómica y bajo el mismo bloqueo del estado;
no toca la carpeta de la skill ni ningún lock. Si ese archivo está dañado o es de una versión que esta no
conoce, `skills list` y `skills show` lo avisan en la salida de error y usan los temas automáticos, y
`skills themes` se niega a escribir sin tocar el archivo.

### Opcional: una línea «para qué sirve» escrita por IA

Todo lo anterior funciona sin IA. Si quieres una frase más humana, en el idioma de la app, puedes pedírsela a
una API compatible con OpenAI que configures: una capa gratuita oficial, OpenRouter, un modelo local (Ollama,
LM Studio) u otro servicio compatible. Está apagado por defecto y cuesta lo que cobre el servicio que elijas;
skillhub no garantiza la compatibilidad, las cuotas ni la facturación de terceros.

```bash
skillhub settings set ai_base_url https://api.example.com/v1   # https; http solo a 127.0.0.1 o [::1]
skillhub settings set ai_model <modelo>
skillhub settings set ai_key_env MI_CLAVE_API                  # opcional: el NOMBRE de la variable, nunca la clave
skillhub skills summarize go-testing                           # una skill
skillhub skills summarize --all                                # todas las que no tienen resumen; antes pregunta con la cantidad
```

- **Qué se envía:** solo el nombre, la descripción del frontmatter, los títulos y el primer párrafo legible del
  `SKILL.md`, hasta 4 KiB, marcados como datos no confiables. La petición no lleva herramientas, así que el
  modelo no puede actuar; va con `curl` a `<ai_base_url>/chat/completions`.
- **La primera vez** la app muestra qué se envía y a qué dirección, y pide que lo aceptes (una vez por
  dirección; `--yes` lo acepta en la línea de comandos). Si cancelas, no se envía nada. Un servicio local
  también puede reenviar los datos a otro lado. Se envía exactamente lo que se mostró: si los ajustes
  cambian entre medio, no se envía nada.
- **La clave** se lee de la variable que nombra `ai_key_env` y se le pasa a `curl` por su entrada estándar:
  nunca va en los argumentos, en disco, en un mensaje ni en pantalla.
- **La respuesta** debe ser exactamente `{"summary": "..."}`: una sola línea de texto simple de hasta 140
  caracteres, sin enlaces ni Markdown. Cualquier otra cosa (campos de más, llamadas a herramientas, una
  respuesta cortada, un error HTTP, una demora, una frase que contiene la clave) se descarta y se informa,
  no se guarda nada y queda la línea automática. No se envía nada si `insights.json` está dañado (la
  respuesta no se podría guardar) ni si el `SKILL.md` de la skill es un enlace que sale de su carpeta.
- **Se paga una vez por skill:** un resumen válido se guarda en `insights.json` con `summary_source: "ai"`, su
  idioma y el contenido para el que se escribió, y no se vuelve a pedir aunque cambies de modelo. Si la skill
  cambia, la frase guardada se sigue mostrando con la marca «puede estar desactualizado» y nunca se borra
  sola; la skill queda pendiente otra vez para `--all`, y pedirla de nuevo pide confirmación antes. En otro
  idioma se muestra la línea automática y la frase guardada se conserva. No hay reintentos automáticos; un
  lote se detiene en el primer fallo, y en la interfaz `esc` cancela un lote y conserva lo ya guardado.
- La IA solo escribe la frase: nunca cambia los temas ni tus correcciones.

### Ejemplo: revisar una actualización antes de aplicarla

```bash
skillhub check                  # busca actualizaciones en GitHub y sitios web; no aplica nada
skillhub updates list           # las pendientes y las bloqueadas
skillhub updates show <skill>   # sus capacidades, etiquetas de riesgo, archivos y diff
```

Hasta aquí ninguna skill cambió: `check` prepara cada actualización en una carpeta propia de skillhub y
guarda lo que encontró en su estado. El diff son las líneas que cambian. Las etiquetas de riesgo avisan,
por ejemplo, de que una actualización «toca scripts», pide «permisos nuevos» o trae «texto
sospechoso»; informan, pero no deciden. Si la actualización te convence,
`skillhub updates apply <skill>` muestra lo que va a aplicar y pide confirmación, y
`skillhub undo <skill>` la deshace. Con una sesión iniciada en `gh`, `check` tiene un límite mucho
mayor y acceso a repositorios privados; sin `gh` o sin sesión, los repositorios públicos se revisan
con `curl` (60 consultas por hora). Las de sitios web se revisan siempre con `curl`.

## Compatibilidad y límites

**Estado.** Están terminadas las versiones 1, 2 y 3; la versión 4 añade las capacidades antes del diff,
el peso en contexto, el aviso de skills parecidas, la instalación global desde el lock de otra máquina,
las actualizaciones de sitios web y la interrupción limpia. skillhub se desarrolla y se prueba
en Linux.

| Sistema | Arquitectura | Binario de publicación |
|---|---|---|
| Linux | `amd64` (x86-64) | `skillhub_linux_amd64.tar.gz` |
| Linux | `arm64` (AArch64) | `skillhub_linux_arm64.tar.gz` |
| Windows con WSL2 | `amd64` o `arm64` | El binario de Linux, instalado dentro de WSL2 |
| macOS y Windows nativo | — | Sin soporte todavía ni binarios |

Los comandos `background` gestionan la revisión en segundo plano en Linux y requieren systemd
en la sesión de usuario. El inventario y la revisión manual no requieren systemd.

**Dónde busca.** En el almacén, `~/.agents/skills` (la carpeta compartida donde instala `npx skills`), y
en el directorio global de skills de cada agente que conoce. Su tabla de agentes viene de la
documentación de `npx skills`; si en tu máquina un agente guarda sus skills en otro lugar, corrígelo como
se explica [más abajo](#si-un-agente-guarda-sus-skills-en-otro-lugar).

**Si no puede leer una carpeta.** Si una carpeta o un archivo de una skill no se puede leer (por ejemplo, por
permisos), skillhub muestra las skills que sí leyó, escribe en la salida de error «No se pudo leer <ruta>»
(con la causa cuando la conoce) y, en la TUI, el mismo aviso arriba en cada pantalla. Qué se rechaza mientras
haya algo sin leer:

- **Se rechazan, al planificar y otra vez al aplicar:** eliminar (también un grupo), desactivar, enlazar,
  quitar un enlace, adoptar desde `OFF/` y cada reparación de Salud. Todas deciden a partir de una observación
  completa de las carpetas de todos los agentes, y lo que no se leyó podría ser justo lo que cambia el
  resultado. El mensaje nombra la ruta y dice que no se cambió nada. En Salud no se ofrece ninguna
  reparación mientras tanto.
- **No se rechazan por una carpeta ajena: activar e instalar.** No observan todas las carpetas: leen solo las
  rutas concretas que necesitan. Instalar comprueba que su destino no existe (una ausencia comprobada, no
  supuesta) y activar lee el almacén. Si esa ruta concreta no se puede leer, la operación falla sin cambiar
  nada; si la ilegible es otra, siguen funcionando.
- **Una carpeta que sí se comprobó que no existe no es un problema:** no genera aviso.

La salida de `skillhub scan --json` sigue siendo la misma lista; el aviso va por la salida de error. Revisa la
ruta que se nombra y vuelve a ejecutar.

**Qué deja fuera.** Las skills que trae o gestiona otra herramienta (los plugins de Claude Code, las
carpetas propias de algunos agentes, como Cursor y Codex, y las copias que gestiona gentle-ai), las de
nivel de proyecto (salvo para eliminar copias independientes del proyecto actual, como se detalla más abajo) y lo que pongas en la lista
`ignore` de los [ajustes](#ajustes).

**De dónde viene cada skill.** skillhub reconoce tres orígenes, y solo los dos primeros reciben
actualizaciones:

| Origen | Cómo lo reconoce | Actualizaciones |
|---|---|---|
| Instalada con `npx skills` o con skillhub | Una entrada en el lock de `npx skills`: el archivo donde `npx skills` registra lo que instaló, `~/.agents/.skill-lock.json` (o `$XDG_STATE_HOME/skills/.skill-lock.json`) | Se revisan en GitHub. Las instaladas desde un sitio web se revisan contra ese sitio |
| Clonada con git | Una carpeta con `.git` y un remoto de GitHub | Se revisan en GitHub y se aplican solo si el clon está limpio y puede avanzar sin fusionar (fast-forward); si no, la actualización queda bloqueada y el clon no se toca. Un clon que no sigue una rama remota no se revisa |
| Sin origen | Cualquier otra carpeta con un `SKILL.md` | No hay con qué compararla |

**Herramientas que usa.** Ver tus skills solo usa `git`, y solo para las carpetas que son clones de git.
Las demás funciones usan estas herramientas:

| Herramienta | Para qué |
|---|---|
| `gh`, con una sesión iniciada (`gh auth login`) | Recomendado para revisar actualizaciones e instalar o reinstalar desde GitHub (límite mucho mayor y repositorios privados); sin `gh` o sin sesión, los repositorios públicos usan `curl` |
| `git` | Reconocer, revisar y actualizar las skills que clonaste con git |
| `curl` | Buscar en skills.sh, instalar desde un sitio web, revisar skills de sitios web y consultar repositorios públicos de GitHub cuando falta `gh` o no tiene sesión (sin credenciales, 60 consultas por hora, redirecciones restringidas a `https://api.github.com/`, SHA del blob de git verificado) |
| `systemctl --user` (systemd) | La revisión en segundo plano |
| `notify-send` | Las notificaciones de escritorio |

### Si un agente guarda sus skills en otro lugar

La tabla de agentes trae el directorio global de skills de cada uno. Si en tu máquina un agente usa
otro, corrígelo en `~/.config/skillhub/agents.local.toml` (o bajo `XDG_CONFIG_HOME`). Cada tabla
`[[agent]]` lleva `id` y `global_dir`, y opcionalmente `reads_universal` (`true` si el agente también lee
el almacén, `~/.agents/skills`). Un `id` que ya está en la tabla corrige ese agente y uno nuevo lo
añade. Un archivo inválido se rechaza nombrando la clave.

```toml
# Codex guarda sus skills en ~/.codex/skills y también lee ~/.agents/skills.
[[agent]]
id = "codex"
global_dir = "~/.codex/skills"
reads_universal = true

# Pi vive en ~/.pi/agent.
[[agent]]
id = "pi"
global_dir = "~/.pi/agent/skills"
reads_universal = false

# Kilo vive en ~/.kilocode.
[[agent]]
id = "kilo"
global_dir = "~/.kilocode/skills"
reads_universal = false
```

El ejemplo completo y comentado, con los campos opcionales de la versión 2, está en
[`internal/data/agents.local.example.toml`](internal/data/agents.local.example.toml).

## Aprobación, deshacer y recuperar

Ninguna revisión, temporizador ni notificación cambia tus skills: solo cambian cuando tú ejecutas una
acción. Lo que varía según el comando es cómo la apruebas.

| Cómo se aprueba | Comandos | Qué ves antes |
|---|---|---|
| Confirmas en la terminal | `updates apply`; `skills install`, `remove`, `disable`, `enable`, `link`, `unlink` y `adopt-off`; `doctor fix`; `undo v2:<acción>` | `updates apply` muestra cada actualización, la versión a la que lleva y sus etiquetas de riesgo. Los demás muestran su plan: los pasos, los agentes afectados y un identificador |
| Apruebas con opciones, sin pregunta | `updates apply --yes`; `--yes --plan <id>` en los comandos de gestión | `updates apply --yes` aprueba las actualizaciones pendientes en ese momento, sin mostrártelas. `--yes --plan <id>` aprueba solo el plan que viste antes (por ejemplo, con `--dry-run`), y se niega si cambió |
| Actúa al ejecutarlo | `updates skip`, `undo <skill>` de una actualización, `recover`, `settings set`, `background enable` y `background disable` | Nada, salvo que uses `--dry-run`, que todos admiten. `undo` pide una confirmación aparte si la carpeta cambió después de aplicar |

`--dry-run` muestra lo que haría el comando sin cambiar nada. Sin una terminal, los comandos que piden
confirmación se niegan, salvo que los apruebes con opciones. Los demás comandos (`scan`, `check`,
`updates list`, `updates show`, `history`, `doctor`, `settings show`, `background status`,
`skills search` y `skills popular`) no cambian tus skills; algunos guardan datos propios de skillhub,
como el resultado de una revisión o una caché.

En la interfaz interactiva, aplicar, deshacer y cada operación de gestión muestran un resumen y esperan
tu confirmación (`s` o `enter`; `n` o `esc` cancela). Omitir una versión (`o`), ignorar una skill (`x`)
y cambiar un ajuste actúan al instante y no tocan los archivos de ninguna skill.

### Deshacer

Antes de aplicar una actualización o una operación de gestión, skillhub guarda una copia de respaldo de
lo que va a cambiar; en la ayuda y en la salida se llama *snapshot*. Con ella se deshacen:

- **Una actualización aplicada:** `skillhub undo <skill>`; `--to <snapshot>` elige otra copia en lugar
  de la de la última aplicación. Si la carpeta cambió después de aplicar, `undo` guarda antes una copia
  de su estado actual y pide una confirmación aparte.
- **Una operación de gestión** (instalar, eliminar, activar, desactivar, enlazar, quitar un enlace o
  reparar): al terminar, cada una dice cómo deshacerla, por ejemplo
  `skillhub undo v2:disable --to <snapshot>`. Ese deshacer muestra su plan, se aprueba igual que la
  operación y se niega si algo cambió después (y en una skill de proyecto, exige volver a abrir skillhub
  desde ese mismo proyecto). Un deshacer no se puede deshacer.

`skillhub history` lista lo que se aplicó, deshizo, omitió o recuperó. En la interfaz, `z` deshace lo
último que hiciste en la sesión y, en el Historial (`h`), `u` deshace la operación elegida.

### Si una operación se interrumpe

Si skillhub se corta a mitad de una escritura, deja un registro de la operación y no la repara solo:

- aplicar, omitir, deshacer y las operaciones de gestión se niegan, y lo explican, hasta que ejecutes
  `skillhub recover`; si lo que se cortó fue una actualización o un deshacer, además todo comando lo
  avisa;
- al abrirse, la interfaz interactiva lo dice y no muestra nada más hasta resolverlo: `r` o `enter`
  ejecuta el mismo `recover`, y `q` sale.

`recover` resuelve la operación: la revierte si no llegó a completarse o termina de cerrarla si ya se
había completado. Sin ninguna operación pendiente, borra los restos incompletos: copias de respaldo sin
terminar y la copia de una instalación que se cortó. `skillhub recover --dry-run` dice qué haría.

### Interrumpir skillhub (`ctrl+c`, `SIGTERM` o cerrar la terminal)

- **Lectura, revisión o preparación:** la primera señal cancela de inmediato y sale con `130` (`SIGINT`),
  `143` (`SIGTERM`) o `129` (`SIGHUP`, al cerrar la terminal); un segundo `ctrl+c` o `SIGTERM` sale ya.
- **Pregunta de confirmación:** la primera señal cuenta como «no»; una segunda sale ya.
- **Escritura en curso:** la primera señal avisa «terminando el cambio…» y la deja terminar o revertir
  con un plazo de 3 minutos (al vencer, falla y revierte). Una segunda repite el aviso.
  `updates apply --all` termina la skill actual y omite las demás. `SIGKILL` sigue requiriendo `recover`.
- **Interfaz de terminal:** `SIGTERM` y cerrar la terminal hacen lo mismo: la escritura termina o se
  revierte y la app sale sola. Durante una escritura, `q` y `ctrl+c` no salen: avisan que esperes.

### No uses `npx skills` al mismo tiempo

`npx skills add`, `update` y `remove` reescriben el lock de `npx skills` sin ninguna protección, y
skillhub no puede impedirlo. No los ejecutes mientras skillhub cambia tus skills (al aplicar, deshacer,
recuperar o gestionar una). Al aplicar o deshacer una actualización, skillhub vuelve a leer el lock antes
de escribir y revierte si cambió; pero si `npx skills` escribe después a partir de una lectura anterior,
la skill aparecerá como modificada localmente.

## Referencia

Los detalles de cada parte, para cuando los necesites.

### Comandos

```text
skillhub                                    abre la interfaz interactiva, en una terminal
skillhub tui                                abre la interfaz interactiva
skillhub scan [--json]                      lista las skills instaladas
skillhub check [--if-due] [--notify] [--exit-code] [--json]
                                            revisa si hay actualizaciones; nunca aplica nada
skillhub updates list [--json]              actualizaciones pendientes y bloqueadas
skillhub updates show <skill> [--json]      capacidades, etiquetas, archivos y diff de una actualización
skillhub updates apply <skill>... | --all [--yes] [--dry-run]
                                            aplica actualizaciones tras tu confirmación
skillhub updates skip <skill> [--dry-run]   omite esa versión hasta que el autor publique otra
skillhub history [--json]                   lo que se aplicó, deshizo, omitió o recuperó
skillhub undo <skill> [--to <snapshot>] [--dry-run] [--yes --plan <id>]
                                            deshace una actualización o una operación de gestión
skillhub recover [--dry-run]                resuelve una operación interrumpida
skillhub settings show                      muestra los ajustes
skillhub settings set <key> <value> [--dry-run]
                                            cambia check_interval, notifications, ignore, language o las claves ai_*
skillhub background status                  dice si la revisión en segundo plano está activa
skillhub background enable [--dry-run]      activa la revisión en segundo plano
skillhub background disable [--dry-run]     la desactiva y borra sus unidades de systemd

skillhub skills list [--by-theme] [--theme <id>]       las skills, con para qué sirve cada una; por tema si quieres
skillhub skills list --sort weight                     las skills, por el contexto que cargan (estimado)
skillhub skills weight [--agent <id>] [--json]         cuánto contexto cargan tus skills en cada agente (estimado)
skillhub skills similar [--json]                       pares de skills con un propósito parecido; solo informa
skillhub skills show <skill> [--json]                  para qué sirve, tema, estado, agentes que la ven, origen y actividad
skillhub skills themes <skill> (--set <temas> | --auto)  corrige los temas de una skill, o vuelve a los automáticos
skillhub skills summarize (<skill> | --all) [--yes]    opcional: pide a la IA que configuraste la línea «para qué sirve»
skillhub skills install <origen> [--to <harness>...]   instala desde GitHub o un sitio web tras revisarla
skillhub skills install --from-lock <ruta> [--skill <nombre>]... [--to <harness>]... [--recorded] [--dry-run] [--yes --plan <id>] [--json]
                                                       instala las skills del lock global de otra máquina
skillhub skills remove <skill> [--allow-provider]      elimina una skill independiente (o de proveedor con --allow-provider)
skillhub skills disable <skill>                        la desactiva en todos sus destinos gestionados
skillhub skills enable <skill>                         la activa con los enlaces que tenía
skillhub skills link <skill> --to <harness>            la enlaza en un agente
skillhub skills unlink <skill> --from <harness>        quita su enlace en un agente
skillhub skills adopt-off                              adopta como desactivadas las skills de ~/.agents/skills/OFF/
skillhub project copy --from <ruta|global> [--theme <id>]... [--skill <nombre>]... [--dry-run] [--yes --plan <id>]
                                                       copia skills de otro proyecto o de tus skills globales al proyecto actual
skillhub doctor                                        lista los hallazgos; solo lee
skillhub doctor fix <hallazgo> [--repair <tipo>] [--canonical <ruta>] [--to <harness>] [--approve-warnings]

skillhub skills search <consulta> [--limit n] [--json] [--refresh]   busca en skills.sh
skillhub skills popular [--theme tema] [--limit n] [--json] [--refresh]   las más instaladas, por tema
```

Los comandos de gestión (el segundo grupo, salvo `doctor`) y `project copy` admiten además `--dry-run` y
`--yes --plan <id>`. `<harness>` es el `id` de un agente, como `claude-code` u `opencode`:
`skillhub scan` los muestra. En `skills install` y `doctor fix`, `--to` se puede repetir o separar con
comas.

### Cómo se indica una skill

`<skill>` es el nombre de la skill o su `id`: `lock:<nombre>`, `parked:<clave>`, `git:<ruta>` o
`dir:<ruta>`, con la ruta relativa al home. Si un nombre corresponde a más de una skill, el comando se
niega y lista los `id`: vuelve a ejecutarlo con el `id` que quieras. En `skills remove` puedes indicar la
clave del almacén o el identificador exacto (`dir:<ruta>`, `lock:<nombre>`, `parked:<clave>`,
`project:.agents/skills/<nombre>` o `project:.claude/skills/<nombre>`); ante cualquier ambigüedad se niega
en lugar de eliminar varias copias por nombre. Las skills en zonas de proveedor se rechazan por defecto;
con `--allow-provider` puedes planificar su eliminación reversible (muestra un aviso explícito de que solo
borra archivos del disco sin actualizar el estado ni el manifiesto del proveedor, y se deshace con `skillhub undo`).
Si una skill de proveedor vive dentro de un clon de Git (`git:<ruta>`), `--allow-provider` elimina la
carpeta raíz completa del clon de forma reversible avisando qué skills incluye.
`_shared/`, los perfiles de diagnóstico, los enlaces simbólicos y los clones de git no-proveedor siguen bloqueados.

### Salida JSON de `skills show`

`skillhub skills show <skill> --json` devuelve un objeto JSON con los valores crudos (sin escapar):

- `id`, `name`, `aliases` (opcional), `description` (opcional): identidad y metadatos de la skill.
- `skillhub_state`: estado en skillhub (`"active"`, `"disabled"`, `"disabled_by_hand"` o `"ignored"`).
- `state` (opcional) e `issues` (opcional): estado de actualización e incidencias del inventario.
- `origin`: origen (`kind`, y `lock` o `git_clone` según corresponda).
- `sightings`: lista de agentes que la ven (`harness`, `harness_name`, `kind` y `entry`).
- `locations`: ubicaciones detectadas en disco (`path`, `agent_id`, `kind`, `content_tree_sha`).
- `activity`: historial de skillhub para esta skill (`at`, `action`, `target`, `v2`, y opcionalmente `operation` y `undo`).
- `disabled_since` y `return_to` (opcionales): fecha y agentes de retorno cuando está desactivada con skillhub.
- `themes`, `technologies` (opcional), `summary` (opcional) y `summary_source`: los temas de la skill (ids, el
  principal primero y a lo sumo dos), las tecnologías que menciona, la línea «para qué sirve» y de dónde salen
  (`"rules"`: las reglas automáticas; `summary_source` es `"ai"` cuando la línea es el resumen de la IA para
  el contenido actual, en el idioma de la app). Una skill desactivada con skillhub no tiene su carpeta a la vista y se
  clasifica solo por su nombre, sin `summary`. Se agregaron al final: ningún campo anterior cambia.
- `themes_source` (`"user"`) y `themes_stale` (opcionales): solo aparecen cuando corregiste los temas de la skill con
  `skills themes`; `themes_stale` es `true` si la skill cambió desde entonces («puede estar desactualizado»).

### Códigos de salida

`0` éxito y `2` error o rechazo. `check --exit-code` termina con `1` cuando hay actualizaciones
pendientes; sin esa opción, tenerlas sigue siendo un éxito. `updates apply` termina con `2` si alguna
actualización fue rechazada o falló. `skills install --from-lock` termina con `2` si alguna skill
elegida quedó fuera. Cortar una lectura, revisión o preparación con `ctrl+c`, `SIGTERM` o al
cerrar la terminal termina con `130`, `143` o `129` (si la única escritura terminó, devuelve su propio código).

### Actualizaciones en detalle

- **La confirmación vale solo para lo que se mostró.** `updates apply` muestra el `id` de cada
  candidato, la versión a la que lleva, sus etiquetas de riesgo y qué cambia en el comportamiento (con
  `--all`, una línea por skill con lo que aparece), y pide confirmación. Si una revisión reemplazó un
  candidato mientras tanto, se rechaza y hay que revisarlo de nuevo. `--yes` aprueba los candidatos
  pendientes en el momento de ejecutarse, sin mostrártelos antes. Sin una terminal y sin `--yes`,
  `apply` se niega.
- **Qué cambia en el comportamiento.** Antes del diff en `updates show` (y en `updates apply` y
  `skills install`), skillhub enumera las capacidades detectadas por reglas sobre el texto: red,
  comandos, scripts, ejecutables, rutas sensibles, credenciales, herramientas permitidas e instrucciones
  sensibles, además de archivos sin leer y una sola línea `Menciona:`. Sale de reglas sobre el texto y
  puede haber cosas que no detecte: «Sin cambios detectados» nunca significa que sea segura, así que lee
  el diff. `updates show --json` añade `capabilities` y `unanalyzed` sin cambiar los campos existentes
  (o deja `capabilities` en `null` y añade `capabilities_error` si el análisis falló).
- **Una skill que editaste a mano** se revisa con dos diffs: tus cambios (de la versión registrada a la
  instalada) y los del autor (de la versión registrada a la del repositorio de origen). `updates show`
  los muestra en dos secciones y, con `--json`, en los campos `registered_to_installed` y
  `registered_to_upstream`; en la interfaz interactiva, `v` alterna entre las dos vistas del diff. Si la
  versión registrada ya no está en el repositorio de origen, se muestra solo el diff de la instalada a la
  de origen (`installed_to_upstream` en JSON) y se indica. Aplicar reemplaza tus cambios por la versión
  del autor; tus cambios se conservan en una copia de respaldo.
- **`updates apply --all`** deja fuera las skills que editaste a mano y las bloqueadas, e indica cuáles;
  las que editaste se aplican nombrándolas. Las demás se aplican una tras otra, y un fallo no detiene ni
  revierte a las otras.
- **Operación de gestión sin terminar.** Mientras exista el registro de una operación de gestión
  (`operation-v2.json`, en el directorio de estado), `check`, `updates apply`, `updates skip` y `undo`
  (también con `--dry-run`) se niegan sin escribir nada y lo explican: «hay una operación de gestión de
  skills sin terminar; ejecuta «skillhub recover»». `recover --dry-run` lo dice, y `recover` la
  resuelve: la revierte si no llegó a completarse o termina de cerrarla si ya se había completado. Si
  además quedó interrumpida una actualización, un segundo `recover` la resuelve. La revisión en segundo
  plano tampoco notifica ni guarda nada mientras tanto.

### Gestión de skills en detalle

Una skill administrada vive una sola vez en el almacén, `~/.agents/skills/<clave>`, y cada agente de
destino que no lee el almacén directamente la ve por un enlace simbólico.

- **El plan y su identificador.** Cada comando muestra primero su plan: los pasos, los enlaces que se
  quitan o se crean, los agentes que siguen viendo la skill, los enlaces en carpetas que skillhub no toca
  y que quedarán rotos, las otras copias con el mismo nombre, las actualizaciones pendientes que pasarán
  a reemplazadas, los agentes abiertos ahora y cuáles conviene recargar después. Termina con el
  identificador del plan, que cubre la acción, los destinos, la copia que se conserva, el origen y el
  estado del lock.
- **La aprobación.** Sin opciones, el comando pide confirmación en la terminal, y la confirmación vale
  solo para el plan que mostró. Sin una terminal se niega. `--dry-run` muestra el plan y no escribe nada;
  si hay una operación interrumpida, se niega igual que la ejecución real y pide `skillhub recover`.
  `--yes` exige `--plan <id>`, el identificador de un plan que viste: por ejemplo,
  `skillhub skills disable mi-skill --dry-run` y después
  `skillhub skills disable mi-skill --yes --plan <id>`. Sin `--plan`, `--yes` se niega y explica cómo
  obtenerlo.
- **Plan cambiado.** Al aprobar, skillhub vuelve a calcular el plan. Si ya no es el que aprobaste (por
  ejemplo, porque apareció un enlace nuevo o cambió el lock), se niega, muestra el identificador nuevo y
  no ejecuta nada: nunca ejecuta en silencio un plan regenerado.
- **Instalar.** Desde GitHub: `owner/repo`, `owner/repo@skill`, `owner/repo/ruta` o la URL
  `github.com/o/r/tree/ref/ruta`. También desde un sitio web que publica sus skills en
  `/.well-known/agent-skills/`, como hace `npx skills add <url>`: `https://sitio@skill`, por ejemplo
  `skillhub skills install https://uizze.sh@ui-taste` (sin `@skill`, el sitio debe publicar una sola).
  Antes del plan muestra la revisión completa de la copia preparada: qué trae la skill (capacidades
  detectadas), archivos, etiquetas de riesgo y diff contra una carpeta vacía. Toda instalación lleva la etiqueta «permisos nuevos», porque la skill entera
  es nueva en esta máquina. Sin `--to`, los destinos son los agentes detectados que se proponen; es una
  propuesta que apruebas con el plan, nunca un permiso automático. El identificador de una instalación
  termina en `@<milisegundos>`: es la hora que registra su entrada del lock, y con ella `--yes --plan`
  vuelve a calcular exactamente el mismo plan. Mientras haya una operación pendiente, instalar se niega
  antes de escribir nada y pide `skillhub recover`. Los errores de GitHub (un repositorio o un ref que no
  existen, el límite de uso con la hora local de reintento, gh sin sesión, ni gh ni curl instalados o sin red) se explican en español.
- **La copia preparada** para la revisión vive en `~/.agents/.skillhub/staging/` solo mientras se usa:
  si el plan no se aplica (`--dry-run`, una negativa, un plan cambiado o una confirmación que no llega),
  se borra, y también al deshacer la instalación, así que el home queda como estaba. Si skillhub se cortó
  mientras preparaba o borraba esa copia, y no hay ninguna operación pendiente, lo que quede en
  `staging/` no es de nadie: `skillhub recover` lo borra y dice que eliminó restos incompletos, y la
  siguiente instalación también lo borra. Mientras haya una operación pendiente, `staging/` no se toca.
- **Tus skills globales en otra máquina.** Trae el lock global de `npx skills` del otro equipo
  (`~/.agents/.skill-lock.json`) y ejecuta
  `skillhub skills install --from-lock ~/copia/.skill-lock.json --dry-run`. Ese lock **no es de
  confianza**: tiene que ser un archivo normal de 1 MiB como máximo, 200 entradas y versión 3; sus URL y
  sus entradas nunca se copian, y cada skill se descarga y se revisa de nuevo. skillhub lista cada entrada
  con su origen y qué pasa con ella aquí (se puede instalar, ya está instalada, otro origen, desactivada,
  fija un ref, no instalable y por qué). Sin `--skill` se eligen las de GitHub que faltan aquí; las de
  sitios web solo se instalan si las pides con `--skill <nombre>`. La revisión muestra, por skill, su versión, si es
  igual a la de la otra máquina o cambió desde entonces, su riesgo y lo que trae, y los agentes a los que
  llegará; con `--dry-run` muestra además todo el contenido que se instalaría. Una
  sola confirmación cubre todo el lote (máximo 25), `history`, `undo` y `recover` lo tratan como una sola
  operación y sin terminal hace falta `--yes --plan <id>`. `--recorded` instala la versión registrada
  cuando el lock guarda el commit (un lock escrito por `npx skills` puede no guardarlo); ese commit lo
  elige el lock y puede venir de un fork, así que lee el contenido. Si alguna no se
  puede preparar, se lista con su motivo, se sigue con las demás y el comando termina con `2`; si no se
  puede ninguna, no cambia nada. `--json` escribe la lista, lo preparado, lo que falló (con un código
  estable), el plan y su identificador; necesita `--dry-run` o `--yes --plan <id>`.
- **Lo mismo en la TUI.** En Instalar (3), escribe la ruta de ese lock en el campo de origen: solo lo
  que empieza por `/`, `~/`, `./` o `../` se lee como lock; lo demás es un origen, como antes. La lista
  llega con las mismas marcas que el comando; `espacio` marca o desmarca una fila instalable (máximo
  25), la fila enfocada dice por qué no se puede instalar y `v` cambia entre la versión actual y la
  registrada. `enter` prepara (`esc` cancela). La revisión muestra de cada skill su versión, la
  comparación, el riesgo y las capacidades, `enter` muestra todo su contenido, `i` elige los agentes y
  una sola confirmación instala el lote. `z` lo deshace entero y el Historial dice cuántas y cuáles.
  Salir de esos pasos o de la app borra las copias preparadas.
- **Instalar desde un sitio web.** El origen se muestra como «sitio web uizze.sh (no es GitHub)».
  skillhub busca el índice donde lo busca `npx skills` 1.9.0: `/.well-known/agent-skills/index.json` y
  después `/.well-known/skills/index.json`; si la URL tiene una ruta, solo bajo esa ruta, nunca en la
  raíz del sitio. Acepta el índice antiguo (`files[]`) y el de la versión 0.2.0 (`url` y `digest`, que
  se verifica); una skill publicada como archivo comprimido no se instala. Se lee solo por `https`, con
  `curl`, sin seguir redirecciones, y solo archivos del mismo sitio y bajo la dirección indicada, con
  rutas simples (sin `..`, rutas absolutas, caracteres de control ni barras invertidas). Límites: 500
  archivos, 8 MiB por archivo y 32 MiB en total. La revisión, las etiquetas, el diff, el plan, la
  aprobación ligada al plan, el deshacer y `recover` son los de GitHub. La entrada del lock es la que
  escribe `npx skills` 1.9.0 (`sourceType: "well-known"`, `sourceBaseUrl` y `wellKnownDigest`, sin
  `ref`). `skillhub check` también revisa estas skills contra su sitio web; revisar, aplicar, omitir,
  deshacer y `recover` funcionan como con las de GitHub. Un sitio web no publica commits, así que
  skillhub muestra el sitio y apruebas exactamente el contenido que se muestra. Una skill que editaste
  muestra un solo diff, de tu carpeta a lo que publica el sitio. Una skill cuya entrada del lock no
  tiene una huella válida o la dirección del sitio no se puede revisar y lo dice; eliminarla y volver a
  instalarla lo resuelve.
- **Carpetas propias vacías.** Ninguna operación deja vacías `~/.agents/.skillhub/disabled` ni
  `~/.agents/.skillhub`: al activar la última skill desactivada, por ejemplo, se quitan. Nunca se quita
  una carpeta que no sea de skillhub ni una que tenga algo, y si convertiste una de esas carpetas en un
  enlace simbólico o en un archivo, se deja tal cual.
- **Recargar.** La lista «Después, recarga las skills en:» incluye todos los agentes que leen el
  directorio que cambia (OpenCode, por ejemplo, también lee el directorio de skills de Claude Code) y
  nunca menos de los que muestra el plan. `adopt-off` cuenta entre sus destinos los agentes cuyos
  enlaces quita, como Claude Code, por los enlaces de su propia carpeta `OFF/`.
- **Desactivar** quita los enlaces de la skill, guarda aparte su carpeta, en
  `~/.agents/.skillhub/disabled`, y también su entrada del lock, para que `npx skills update` no la
  reinstale. Un agente que tiene una copia propia la sigue viendo, y el plan lo avisa.
- **Activar con una vecina desactivada.** Las entradas del lock vuelven a su posición en el orden
  inverso al que salieron. Si una vecina sigue desactivada, `enable` se niega y nombra la skill que hay
  que activar primero.
- **Eliminar** deja todo en una copia de respaldo reversible con `undo`. Acepta una skill global del
  almacén (activa o desactivada), una carpeta global independiente en el directorio de skills de un
  agente configurado o desactivada a mano en `~/.agents/skills/OFF/`, o una carpeta real directa en
  `.agents/skills` o `.claude/skills` del proyecto desde el que abriste skillhub, seleccionándola por su
  identificador exacto (`dir:<ruta>`, `lock:<nombre>`, `parked:<clave>`, `project:.agents/skills/<nombre>`
  o `project:.claude/skills/<nombre>`). La confirmación muestra las rutas exactas, quita solo los enlaces
  propios seguros y la carpeta elegida, y no altera entradas del lock, homónimos globales ni copias de
  otros ámbitos. Al eliminar una carpeta real del proyecto actual, también quita los enlaces simbólicos
  directos del mismo proyecto que apuntan a esa carpeta para no dejar enlaces rotos (sin tocar enlaces que
  apuntan a otro sitio), y `undo` (o `z` en la TUI) restaura tanto la carpeta como esos enlaces con su
  destino exacto. Rechaza rutas arbitrarias, raíces o copias enlazadas simbólicamente (elegir directamente
  un enlace sigue rechazándose), otros proyectos (superiores o vecinos), copias de proveedores o perfiles,
  y clones de git (o carpetas con `.git`). Para deshacer o recuperar una operación de proyecto, debes
  volver a abrir skillhub en ese mismo proyecto. Si la eliminación se completó pero falló marcar como reemplazadas sus actualizaciones pendientes, se informa
  como un éxito con un aviso. Eliminar una skill desactivada sin carpeta (una entrada guardada aparte con
  la reparación `park_entry`) descarta solo su registro; el plan lo indica con «Sin carpeta».
- **Doctor** solo lee. `doctor fix` aplica la única reparación que admite el hallazgo; si admite varias,
  las lista y pide que elijas una con `--repair`, y si no admite ninguna, explica por qué (por ejemplo,
  las copias de gentle-ai solo se informan). `<hallazgo>` es el identificador que muestra `skillhub doctor`. Para unir copias que
  difieren (la reparación `adopt`), `--canonical <ruta>` elige la copia que se conserva.
- **Reinstalar** una entrada del lock sin carpeta: `skillhub doctor fix <hallazgo> --repair reinstall`.
  Muestra la misma revisión que `skills install` del origen que registra la entrada en GitHub y después
  un plan que quita esa entrada y la vuelve a añadir con el árbol revisado, junto con la carpeta y los
  enlaces. `--to` elige los destinos, como al instalar, y solo se admite con esta reparación; del mismo
  modo, `--canonical` solo se admite con `adopt`. Se aprueba igual que una instalación (el identificador
  termina en `@<milisegundos>`) y se deshace con `skillhub undo v2:reinstall --to <snapshot>`. Se niega
  si el lock ya no tiene la entrada, si la entrada fija un `ref` (skillhub nunca quita un `ref`) o si
  registra otro origen; una entrada que no viene de GitHub no se puede reinstalar.
- **Una skill que falta en el proyecto:** dentro de un proyecto, `skillhub doctor` también lista las
  skills que registra su `skills-lock.json` y cuya carpeta no está en `.agents/skills` ni en
  `.claude/skills` (`missing_in_project:<nombre>`; en la TUI, la fila dice «Falta en el proyecto», en la
  vista por temas y en Salud). Solo informa de lo que leyó: una carpeta que no pudo leer no es «faltante».
  Se repara con `skillhub doctor fix missing_in_project:<nombre> --repair install_in_project`, que muestra
  la revisión de la skill en GitHub, en el commit que registra el lock, y después el plan; o con
  `--repair copy_from_global`, que solo se ofrece cuando una de tus skills globales tiene el mismo origen
  y el mismo contenido que el lock, y la copia sin red. Ninguna escribe el lock ni un `ref`. Si el plan
  tiene avisos (el lock no registra un commit, así que se instala la punta del repositorio, o el contenido
  descargado ya no coincide con el `computedHash` que registra el lock), solo se aplica con
  `--approve-warnings` (en la TUI, con `a`). En la TUI, en la fila de una skill que falta, `i` la instala desde GitHub y `b` la copia de tus globales (cuando coinciden). Se deshace con `skillhub undo v2:restore-missing`: la carpeta
  se va y la entrada del lock se queda. Solo se reinstalan skills de GitHub; cualquier otro origen se
  informa con su motivo y sin acción.
- **Dotfiles enlazados.** Si un directorio de configuración, como `~/.claude`, es un enlace simbólico
  (por ejemplo, gestionado con stow), los enlaces que crean `link`, `install` y las reparaciones son
  relativos a su ruta real, como los escribe `npx skills`, y por eso resuelven.

### Peso en contexto y skills parecidas

- **Peso en contexto** (`skills list --sort weight`, `skills weight [--agent <id>] [--json]`): estima
  cuánto carga siempre cada agente de tus skills globales (`tokens ≈ caracteres / 4`, siempre con `≈`).
  Usa reglas documentadas para Claude Code, Codex y Gemini CLI, y la regla general (marcada «sin
  confirmar») para los demás. Cuenta las skills ignoradas (y lo indica), muestra las de proyecto en un
  subtotal aparte y no mide skills de proveedores. No suma agentes entre sí ni los `SKILL.md` completos.
  Un peso desconocido sale como `null` en JSON, nunca `0`.
- **Skills parecidas** (`skills similar [--json]`): lista pares de skills globales cuyo nombre y
  descripción tratan de lo mismo y que algún agente ve a la vez, con las palabras compartidas. Es
  informativo y nunca propone quitar ninguna. Al basarse en reglas sobre el texto, prefiere omitir pares
  (sobre todo en idiomas distintos) antes que dar falsas alarmas.

### Buscar en skills.sh

- `skills search` y `skills popular` no instalan nada. Para instalar un resultado usa
  `skillhub skills install <origen>`, con la revisión, el plan y el deshacer de siempre:
  `owner/repo@skill` para GitHub, o `https://sitio@skill` para un resultado de un sitio web que publica
  `/.well-known/agent-skills/` (por ejemplo `https://uizze.sh@ui-taste`), que se marca como «sitio web
  (no es GitHub)». Un resultado que la instalación no admite se marca como no instalable.
- «Populares» no es el ranking oficial de skills.sh, que exige una credencial: se arma con las búsquedas
  fijas de cada tema de la lista de temas (por ejemplo, `media`: `video`, `image` y `audio`), sin
  repetidos y ordenadas por instalaciones. `skills popular --theme <id>` muestra solo las de un tema (los
  ids están en `skills popular --help`); sin `--theme`, las de todos. `Otra` no tiene populares. Cada
  consulta puede actualizar la caché propia `catalog.json`; nunca toca tus carpetas de skills, los locks
  ni el proyecto.
- `--limit` va de 1 a 100; por defecto, 20 en `search` y 30 en `popular`.
- Los resultados se guardan una hora en la caché; `--refresh` vuelve a consultar. Si skills.sh no
  responde y hay resultados guardados, se usan con un aviso.
- Requiere `curl`. `SKILLS_API_URL` cambia la dirección del catálogo (solo `https`).

### Copiar skills a un proyecto

`skillhub project copy` y, en la interfaz, `p` en la pestaña **3 Instalar** (solo dentro de un proyecto) traen
skills de otro proyecto, o de tus skills globales, al proyecto actual, que es la carpeta desde la que
ejecutas skillhub. No se copia nada hasta que apruebes el plan.

- **El origen** es la ruta de otro proyecto (sirven `~/…` y las rutas relativas) o `global`. En la
  interfaz, `tab` cambia entre escribir un proyecto y tus skills globales. El origen nunca se modifica.
- **Qué copiar.** `--theme <id>` copia todas las skills de un tema (los ids están en
  `skillhub project copy --help`, y uno desconocido se rechaza con la lista) y `--skill <nombre>`, una por nombre; ambos se pueden repetir. Sin ninguno de
  los dos, el comando solo lista lo que ofrece el origen, por tema, y marca las que ya están en este
  proyecto. En la interfaz las skills van agrupadas por tema: `espacio` marca una skill o, sobre un tema,
  todas las suyas, y `enter` muestra el plan.
- **Una skill que ya está en el proyecto** (una carpeta en `.agents/skills` o `.claude/skills`, o una
  entrada con ese nombre, o con el que le daría `npx skills`, en `skills-lock.json`) aparece como «ya está en este proyecto» y no se puede
  marcar. Copiar nunca reemplaza nada.
- **Archivos reales.** Si el origen tiene un enlace (por ejemplo, una skill global en el almacén), se
  copian sus archivos, nunca un enlace que apunte fuera del proyecto, para que el repositorio las lleve
  solo.
- **Dónde quedan**, como las deja `npx skills add`: la carpeta en `.agents/skills`, el enlace en
  `.claude/skills` y, cuando la skill tiene un origen conocido, su entrada en `skills-lock.json` (nunca con
  `ref`). Si el proyecto ya usa en todas sus skills la distribución contraria, se sigue esa. Las carpetas
  de skills de otros agentes no se enlazan: el plan lo dice.
- **Entradas de orígenes especiales.** Una skill que vino de `local`, `node_modules` o `via` se copia sin
  entrada en el lock. Una que vino de un sitio web (`well-known`) o de una descarga se copia con su entrada
  solo si su origen está completo y sus archivos siguen coincidiendo con el hash que registró; si no, se
  copian solo los archivos, y el plan avisa de que el lock no permite restaurarla. Una copia que cambiaste
  después de instalarla (su hash ya no coincide) también se copia sin entrada, con un aviso.
- **Desde las skills globales,** una skill que está en el lock global conserva su origen y su ruta; su
  `ref`, si lo tiene, no se copia. Las skills dentro de clones de git no se ofrecen, porque skillhub no
  ejecuta git (ni siquiera para leer un clon): aparecen como «no se pudo leer».
- **Aprobación y deshacer** son los de toda operación: `--dry-run` solo muestra el plan, una ejecución
  interactiva pregunta, y `--yes --plan <id>` aprueba un plan que ya viste. Se deshace con
  `skillhub undo v2:copy --to <snapshot>`, que quita solo lo copiado y no toca una copia que cambiaste
  después. El lock global no se toca nunca, y skillhub nunca ejecuta git en el proyecto: subir las skills
  es decisión tuya.

### La interfaz interactiva

- **Cuatro pestañas:** 1 Skills, 2 Actualizar, 3 Instalar y 4 Salud; `tab` las recorre. Entre
  paréntesis, cuántas skills hay, cuántas actualizaciones están pendientes y cuántos problemas se pueden
  reparar. `h` abre el Historial y `c` los Ajustes desde cualquier pestaña; `esc` vuelve. `r` revisa si
  hay actualizaciones, `ctrl+r` o `f5` recarga el inventario local desde disco y `q` sale.
- **Teclas:** todas son letras minúsculas. Si Bloq Mayús está activado, la mayúscula hace lo mismo, pero
  nunca se muestra; lo que escribes en un filtro o en un campo conserva sus mayúsculas. Ninguna letra
  tiene dos significados en la misma pestaña. Las listas se mueven con las flechas, PgUp, PgDn, `home` y
  `end`. La línea de abajo muestra siempre las teclas de la pestaña y de la fila actual; `?` abre la
  ayuda de la pestaña.
- **Skills:** arriba, un resumen («17 skills · 12 activas · 5 desactivadas · 2 con actualización · 3 con
  problemas», más «· 2 ignoradas» cuando ignoras alguna). A la izquierda, las skills globales y las del proyecto
  actual, cada grupo organizado por tema (la vista por defecto; ver abajo), con un ícono por fila
  (`●` activa, `↑` con una actualización, `○` desactivada, `⚠` con problemas, `-` ignorada); a la
  derecha, el panel de la skill: primero para qué sirve, su tema y sus tecnologías; después su situación
  y el paso recomendado, los agentes que la ven de verdad, su origen y las acciones que admite; al final,
  la descripción original completa. El panel solo ofrece acciones que la
  app puede planificar para esa fila; las skills gestionadas por un proveedor o plugin (como un plugin de
  Claude Code o `gentle-ai`) muestran la etiqueta `proveedor` e indican quién las gestiona y a qué
  superficie acudir, y cuando pertenecen a un proveedor confirmado permiten eliminarlas con `e` mostrando
  un aviso explícito antes de confirmar (en plugins o skills de proveedor instalados como clon de Git,
  elimina la carpeta completa del clon de forma reversible indicando qué skills incluye). `/` busca,
  `f` filtra por estado (todas, activas, desactivadas, con problemas, con actualización, ignoradas,
  parecidas) y `g` muestra solo lo que ve un agente («Qué ve Claude Code») junto con su peso estimado
  siempre cargado. `y` alterna el orden por peso en contexto estimado, y cuando una skill global se
  parece a otra el panel muestra «Se parece a: …» con el motivo. Por debajo de 100 columnas, el panel
  va debajo de la lista.
- **Skills por tema:** la pestaña Skills se abre agrupada por tema, sin que tengas que clasificar nada.
  Primero van las globales («── Globales (14) ──») y después, dentro de un proyecto, las suyas («── Proyecto
  actual (3) ──»), cada sección con sus propios temas; el número cuenta skills, así que una con dos temas
  cuenta una vez, y una sección sin skills no se muestra. Cada encabezado de tema (`▾ Pruebas (4)`) dice
  cuántas skills tiene en esa sección, los temas con más skills van primero (con empate, por orden
  alfabético) y «Otra» siempre al final. Cada fila muestra su ícono, el nombre y para qué sirve. Una skill
  con dos temas aparece en los dos: es la misma skill, así que cualquier acción (eliminar, desactivar,
  elegir agentes…) hecha desde uno de los dos lugares se ve en ambos y planifica exactamente lo mismo que
  desde la lista plana. `espacio` o `enter` sobre un encabezado pliega o despliega su tema solo en esa
  sección (`←` pliega el tema de la fila y `→` lo despliega; todos empiezan desplegados y el pliegue no se
  guarda al salir). `/`, `f` y `g` filtran dentro de cada tema y esconden los temas que quedan vacíos. `w`
  alterna entre esta vista y la lista plana de antes, con las mismas dos secciones. (Se eligió `w` porque
  `v` ya abre el `SKILL.md` de la skill.) `t` sobre una skill abre sus casillas de temas («¿En qué temas
  va?»): `↑/↓` eligen, `espacio` marca, `enter` guarda (no se guarda sin al menos un tema), `a` vuelve a los
  temas automáticos y `esc` cancela. Una skill corregida lleva una marca `✎` junto al nombre y su panel dice
  «Clasificación: corregida por ti», con «(puede estar desactualizado)» si su contenido cambió. Guardar solo
  escribe `insights.json`; no toca ninguna carpeta de skill ni lock.
- **Teclas de Skills:** `d` desactivar, `a` activar, `e` eliminar (disponible para skills del almacén,
  desactivadas, en `OFF/`, carpetas globales independientes de un agente que no sean clones de git,
  copias reales y clones de Git de proveedores confirmados con aviso explícito y respaldo reversible,
  carpetas reales directas en `.agents/skills` o `.claude/skills` del proyecto actual y filas del filtro
  «ignoradas», manteniendo la lista `ignore` en `settings.toml`), `l` elegir en qué agentes está
  (casillas: espacio marca, `enter` confirma; cada enlace que cambia es un plan con su propia
  confirmación), `o` desactivarla de verdad (una skill apagada a mano en `OFF/` que algunos agentes
  siguen viendo: adopta todas las de `OFF/` en un solo plan y las nombra), `p` arreglar su enlace roto
  con la reparación de Salud, `x` ignorar (la oculta de skillhub; tus agentes la siguen usando). Con el
  filtro «ignoradas», `x` deja de ignorar la skill elegida y vuelve a aparecer en Skills. Ignorar o dejar
  de ignorar solo cambia `settings.toml`; nunca toca los archivos de la skill.
- **Confirmaciones:** empiezan con una pregunta («¿Desactivar agent-browser?») y unas pocas líneas en
  palabras simples: qué va a pasar, en qué agentes, qué no se pierde, cómo se deshace y qué hay que
  recargar. Debajo, `[s] Sí  [n] No  [v] Ver detalles`: `v` muestra el detalle técnico (rutas, pasos,
  lock e identificador del plan), el mismo que imprime la línea de comandos. Cada acción se aplica solo
  cuando confirmas con `s` (o `enter`) y aprueba exactamente ese plan; si el plan cambió mientras lo
  mirabas, se muestra el nuevo y vuelve a preguntar. Mientras una operación corre, ninguna otra tecla de
  escritura actúa.
- **Deshacer:** después de aplicar algo, la línea de estado dice «Listo: … [z] deshacer»; `z` abre su
  deshacer, con resumen y confirmación. En el Historial, cada línea se lee en palabras simples
  («Desactivaste agent-browser — hace 2 horas — se puede deshacer [u]») y `u` deshace esa operación.
- **Actualizar:** cada actualización lleva un semáforo de riesgo con su consecuencia: `● bajo` (cambia
  solo texto, es decir, las instrucciones que lee el agente), `▲ medio` (scripts, binarios o una edición
  tuya) y `◆ revisar` (permisos de ejecución o texto sospechoso). `enter` muestra las capacidades y los
  cambios, `a` aplica esta, `o` omite esta versión y `t` aplica todas, una por una y sin las modificadas
  por ti ni las bloqueadas.
- **Instalar:** muestra las skills populares de skills.sh al abrir la pestaña. Pulsa `t` para ver el Top
  de un tema (cada pulsación pasa al siguiente y, después del último, vuelve a todos), `/` para buscar,
  `esc` para volver a las populares del tema o `u` para recargar el catálogo. La ficha muestra el origen, las
  instalaciones y si la skill ya está instalada o podría ser un duplicado. Con `enter` eliges un
  resultado para revisar. También puedes pulsar `o` y escribir un origen de GitHub (`owner/repo…`)
  o de un sitio web (`https://sitio[/ruta][@skill]`), aunque el catálogo no esté disponible. Tanto
  desde el catálogo como desde un origen escrito, primero revisas el contenido y sus cambios, luego
  eliges los agentes con casillas y solo se instala si confirmas el plan. Dentro de un proyecto, `p` abre
  «Copiar skills a este proyecto» (véase Copiar skills a un proyecto).
- **Salud:** los hallazgos se agrupan por skill; los que no tienen una skill asociada aparecen aparte.
  Cada hallazgo explica el problema y, cuando corresponde, propone una reparación. Las copias de
  gentle-ai se resumen en una sola línea, porque skillhub no las toca. `enter` muestra cómo reparar el
  hallazgo elegido. Ante dos skills con el mismo nombre, `m` compara sus rutas, los agentes que las ven
  y las diferencias entre archivos, sin modificar nada. El mismo atajo aparece en la ficha de la skill
  cuando hay otra con el mismo nombre; `esc` vuelve a la vista anterior.
- **Ajustes:** cada ajuste lleva una línea que dice qué hace. En «Ignoradas», `enter` abre una casilla
  por skill ignorada, todas marcadas: desmarca las que quieras volver a ver y confirma con `enter`. Un
  nombre de la lista que ya no corresponde a ninguna skill también aparece, para poder quitarlo.
- Los colores se adaptan al fondo claro u oscuro y desaparecen con `NO_COLOR`; los íconos dicen lo mismo
  sin ellos.

### Ajustes

Están en `~/.config/skillhub/settings.toml` (o bajo `XDG_CONFIG_HOME`). Se cambian con
`skillhub settings set <key> <value>` o desde los Ajustes de la interfaz (`c`):

| Clave | Por defecto | Qué hace |
|---|---|---|
| `check_interval` | `1h` | Cada cuánto busca actualizaciones la revisión en segundo plano; el mínimo es `15m` |
| `notifications` | `true` | `false` silencia todas las notificaciones |
| `ignore` | vacía | Nombres o `id` que el inventario deja fuera, separados por comas en `settings set` |
| `language` | según el entorno | Idioma de la interfaz: `es`, `en` o `auto`. Sin ajuste, un `LC_ALL`, `LC_MESSAGES` o `LANG` (el primero que no esté vacío) que empiece por `es` elige español y cualquier otro valor, o ninguno, elige inglés. `auto` quita el ajuste. |
| `ai_base_url` | vacía (IA apagada) | Dirección base de una API compatible con OpenAI para el resumen opcional con IA: `https://…`, o `http://` solo a `127.0.0.1` o `[::1]` (sin `localhost` ni credenciales en la dirección). Un valor vacío la quita |
| `ai_model` | vacío (IA apagada) | El id del modelo; sin `ai_base_url` y `ai_model` no se envía nada ni se lanza ningún proceso |
| `ai_key_env` | vacío | El nombre de la variable de entorno que tiene la clave de la API (un modelo local no la necesita); nunca la clave. `settings show` muestra ese nombre, nunca la clave |

### Revisión en segundo plano

La revisión en segundo plano busca actualizaciones con la app cerrada, en GitHub y en los sitios web
desde los que instalaste tus skills, las prepara y te avisa con una
notificación de escritorio cuando aparece una actualización nueva, cuando una revisión empieza a fallar
o cuando hay una operación interrumpida. Una lista de pendientes sin cambios no se vuelve a anunciar.
Nunca aplica nada.

**Activarla es una acción tuya**: ningún otro comando ni la instalación la activan. Cuando quieras,
ejecuta:

```bash
skillhub background enable
```

Esto escribe `skillhub-check.service` y `skillhub-check.timer` en tu directorio de usuario de systemd
(`~/.config/systemd/user`), apuntando a la ruta del binario que lo ejecutó, y activa el temporizador.
El temporizador se dispara poco después de iniciar sesión y cada 15 minutos, y ejecuta
`skillhub check --if-due --notify`, que revisa solo cuando ya pasó `check_interval` desde la última
revisión exitosa. Cambiar el intervalo nunca reescribe las unidades. `skillhub background status`
muestra su estado y `skillhub background disable` la desactiva y borra las unidades. Si mueves el
binario, vuelve a ejecutar `enable`.

### El estado de skillhub y los binarios anteriores

skillhub guarda su estado en `~/.local/state/skillhub/state.json` (o bajo `XDG_STATE_HOME`). La
versión 2 de ese archivo añade las skills administradas, las desactivadas y los destinos preferidos.

- **Migración.** skillhub lee un `state.json` de la versión 1 tal como está. La primera vez que lo
  escribe, deja antes una copia idéntica en `state.v1.json`, en el mismo directorio, y después escribe la
  versión 2. Los candidatos, las omisiones, los resultados de cada revisión, las marcas de notificación y
  el historial (`journal.jsonl`) se conservan. Si `state.v1.json` ya existe, nunca se sobrescribe.
- **Migración en espera.** Si el `state.json` de la versión 1 registra una operación interrumpida, la
  migración espera: skillhub sigue escribiéndolo en la versión 1 hasta que `skillhub recover` resuelve
  esa operación, de modo que un binario anterior también puede recuperarla.
- **Binarios anteriores.** Un binario de la versión 1 se niega a leer un `state.json` de la versión 2 y
  termina con error antes de escribir nada, así que no puede estropearlo. Si la revisión en segundo
  plano quedó apuntando a un binario anterior, sus revisiones fallarán sin tocar nada: instala el nuevo
  en la misma ruta o vuelve a ejecutar `skillhub background enable`. Para volver a la versión 1, restaura
  `state.v1.json` como `state.json`; lo que se hizo después con la versión 2 no está en esa copia.

## Ejecutar las pruebas

```bash
go test ./...
go vet ./...
```

Las pruebas son herméticas: cada paquete apunta `HOME` y las variables `XDG_*` a un directorio
temporal, rechaza cualquier ruta dentro de tu home real y sustituye `gh`, `git`, `npx` y otras
herramientas por versiones que fallan, de modo que ninguna prueba toca tus skills ni la red. Las pruebas
contra herramientas reales son opcionales y van tras una etiqueta de compilación: `-tags network` para
`gh` y `curl`, y `-tags realgit` para `git`. La matriz de aceptación de la versión 2 corre siempre su
camino rápido (unos segundos); con `go test -tags acceptance ./internal/entrypoints/cli/` además provoca
una caída y un fallo en cada escritura de cada paso, seguidos de dos `recover` (varios minutos).
