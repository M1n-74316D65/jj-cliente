# Guía de uso de jj-cliente

`jj-cliente` es un cliente de escritorio nativo para [Jujutsu (`jj`)](https://github.com/jj-vcs/jj) escrito en Go puro (`CGO_ENABLED=0`) sobre [MyGo](https://github.com/egoist/mygo).

Todas las operaciones de repositorio se ejecutan mediante el CLI oficial `jj` (`>= 0.48.0`) con plantillas estructuradas, guardias explícitos de revisión/operación (`--at-op`) y sin modificar nunca tu configuración global `~/.jjconfig.toml` ni archivos de configuración del repositorio.

---

## 1. Pantalla de inicio y puerta de confianza

Al iniciar sin pasar un repositorio por línea de comandos, `jj-cliente` abre la **Pantalla de inicio**:

- **Indicador de estado (`jj 0.48.0` / `jj no encontrado`)**: Verifica el ejecutable `jj` (`>= 0.48.0`) configurado o detectado al arrancar sin depender de un `PATH` mínimo de escritorio.
- **Descargador verificado de `jj`**: Si no se detecta `jj`, un banner ofrece **Descargar jj 0.48.0…** para bajar la release oficial por HTTPS, validar su hash SHA-256 fijado, extraer el binario de forma segura, limpiar la cuarentena `com.apple.quarantine` en macOS, copiar el archivo `NOTICE` Apache-2.0 junto al binario y guardar su ruta en preferencias.
- **Abrir repositorio…**: Elige una carpeta mediante el selector nativo o escribe una ruta local.
- **Clonar repositorio…**: Ejecuta `jj git clone` con `--colocate` activado por defecto, mostrando el progreso de `stderr` en tiempo real, diálogos Askpass y cancelación limpia.
- **Inicializar repositorio…**: Ejecuta `jj git init` en una carpeta nueva o existente; si detecta `.git`, activa `--colocate` por defecto.
- **Repositorios recientes**: Muestra los últimos 20 workspaces en orden MRU para reabrirlos o quitarlos de la lista.
- **Ajustes**: Abre la ventana independiente de **Ajustes** desde la pantalla de inicio.

### Puerta de confianza del repositorio (`Trust repository?`)

Antes de ejecutar cualquier subproceso `jj` sobre un repositorio, `jj-cliente` inspecciona estáticamente en Go puro los archivos de configuración locales (`.jj/repo/config.toml`). Si existen herramientas personalizadas o hooks locales, solicita aprobación explícita mostrando cada sobrescritura y su origen.

---

## 2. Distribución del espacio de trabajo

Cada repositorio abierto dispone de su propia ventana y cola de escritura serializada:

- **Barra superior**: Nombre del workspace e insignias (`workspace secundario`, `git colocalizado`), indicador de actualización, `Fetch`, `Push`, `Deshacer`, `Rehacer`, `Historial de ops`, `Registro CLI`, `Paleta`, `Abrir…` y `Ajustes`.
- **Banners contextuales**:
  - **Copia de trabajo obsoleta** (`Actualizar copia obsoleta`): Recupera un workspace tras cambios externos (`jj workspace update-stale`).
  - **Vista histórica `--at-op`** (`Volver al presente`): Indica modo solo-lectura al inspeccionar el historial de operaciones.
  - **Avisos del observador y snapshots** y **banner del auto-actualizador** *(oculto en compilaciones sin firma)*.
- **Panel izquierdo**:
  - **Historial (`Log`)**: Barra de filtros con preajustes personalizables (`default`, `::@`, `mine()`, `conflicts()`, `bookmarks()`, `trunk()..@`, `all()`), consejo sobre `description(substring:"...")`, grafo curvo multicolor, insignias (`@`, `conflicto`, `conflicto heredado`, `divergente`, `inmutable`, `raíz`, `oculto`), marcadores, etiquetas y lista virtualizada validada con 50.000+ commits.
  - **Marcadores (`Bookmarks`)**: Crear, fijar, mover, renombrar, eliminar, olvidar, seguir y dejar de seguir marcadores locales/remotos; resolver conflictos multi-destino (`nombre??`); alternar visibilidad de `@git`.
- **Panel derecho (pestañas)**:
  - **Cambios**: Metadatos de la revisión, enlaces a padres, editor en línea **Describir (`⌘S`) / Confirmar (`⌘↵`)**, lista de archivos, botones de resolución de conflictos (`Resolver archivo`, `Resolver todo`) y visor **Diff Unificado / Dividido** con tarjetas de seguridad para archivos > 1 MiB, binarios, enlaces simbólicos o cambios de modo.
  - **Evolución (`Evolog`)**: Línea temporal de versiones del cambio actual con conteo de predecesores y parches `inter_diff().git()`.
  - **Anotar (`Annotate`)**: Lista virtualizada línea por línea con `change-id` corto, autor, antigüedad y texto; al hacer clic en un `change-id`, salta a esa revisión en el historial.

---

## 3. Edición principal e historial

Todas las escrituras pasan por una cola serializada por repositorio protegida con guardias `--at-op`:

- **Describir (`⌘S`) y Confirmar (`⌘↵`)**: Guarda borradores por `change_id` sin pérdida al cambiar de fila; si otro proceso cambia la descripción externamente, ofrece **Usar su versión / Mantener mía**; envía UTF-8 y CRLF intactos por `--stdin`.
- **Acciones sobre revisiones**: `Nueva hija`, `Nuevo merge` (con 2+ filas seleccionadas), `Nueva después`, `Nueva antes`, `Editar` (protegiendo revisiones inmutables), `Abandonar`, `Duplicar`, `Revertir`, `Restaurar desde el padre…`, `Paralelizar`, `Simplificar padres`, `Fusionar en el padre`, `Comparar con @` y `Mostrar ancestros`.
- **Diálogo de Rebase (`⇧R`)**: Selecciona alcance (`-r`, `-s`, `-b`), destino (`-o`, `-A`, `-B`), `--skip-emptied` y vista previa en vivo (`Moverá N revisión(es)`).
- **Arrastrar y soltar (Drag-and-Drop)**: Arrastra filas sobre otra fila para rebasar (`Antes`, `Sobre`, `Después`, o mantén **Shift** para fusionar en destino), o arrastra tarjetas de marcador sobre filas para mover marcadores.
- **Modal de divergencia**: Compara copias divergentes con interdiff en vivo y permite **Converger**, **Abandonar copia** o **Mantener ambas**.
- **Deshacer / Rehacer (`⌘Z` / `⇧⌘Z`)** y notificaciones toast con botón **Deshacer** inmediato.
- **Registro CLI (`⌘L`)**: Muestra cada comando literal `jj` ejecutado, su duración y estado.

---

## 4. Herramientas interactivas (puente IPC)

`jj-cliente` utiliza un servidor local autenticado por token (`--jj-tool`) para ejecutar flujos interactivos dentro de diálogos nativos:

- **Selector de hunks (`Dividir…`, `Fusionar interactivamente…`, `Restaurar interactivamente…`, `Editar diff…`)**: Selecciona archivos, hunks o rangos de líneas concretos respetando saltos CRLF, binarios, symlinks y permisos `+x`.
- **Editor de mensajes (`ui.editor`)**: Pestañas por cada sección `JJ: describe <hex>` (por ejemplo al dividir commits) con metadatos `JJ:` atenuados.
- **Editor de conflictos (`Resolver conflictos…`)**: Analizador puro en Go con fondos por línea, botones **Tomar A / B / ambos / Base / Editar**, navegación `⌘[` / `⌘]`, bloqueo de guardado mientras queden marcadores sin resolver (salvo permiso explícito) y soporte para conflictos de 3+ lados.

---

## 5. Remotos Git, Askpass e Historial de operaciones

- **Git Fetch y Push**: Filtros por remoto, `--all-remotes`, `--tracked`, ramas `-b`, **Previsualizar push (`--dry-run`)**, alertas de marcadores atrasados y recuperación inteligente ante rechazos (`--allow-empty-description`, `--allow-private`, `--allow-conflicts`, `Hacer fetch primero`).
- **Askpass (`jj-cliente-askpass`)**: Solicita usuario, contraseña/token o confirmación de clave SSH (`yes` / `no`) con cancelación inmediata del grupo de procesos, guardado opcional en el llavero del sistema (`mygo.Secrets` con respaldo en memoria) y redacción automática de credenciales.
- **Historial de operaciones (`⌘⇧O`)**: Inspecciona operaciones pasadas, compara cambios con `-p`, activa el **modo solo-lectura `--at-op`** y permite **Restaurar a esta op…** o **Revertir esta op…** con confirmación y opción de deshacer.

---

## 6. Ajustes y tabla de atajos por defecto

Abre **Ajustes** con `⌘,` (macOS) / `Ctrl+,` (Windows/Linux) o el botón **Ajustes**:

- **General**: Ruta personalizada del binario `jj` (`Examinar…`, `Validar`, `Automático`), **Tema** (`Sistema` / `Claro` / `Oscuro`), **Idioma** (`English` / `Español` con cambio en vivo), y alternar snapshot automático.
- **Diff**: Vista predeterminada (`Unificado` / `Dividido`) y líneas de contexto (`0–20`, por defecto `3`).
- **Preajustes de revset**: Añadir, eliminar o restablecer botones rápidos.
- **Atajos de teclado**: Grabación de atajos globales con modificador y teclas simples (`o Shift+tecla`) en el historial, detección de conflictos en el mismo ámbito y botón **Restaurar predeterminados**.

> Nota: Las teclas de navegación (`↑`, `↓`, `←`, `→`, `Enter`, `Espacio`, `Escape`, `Tab`, `Retroceso`, `Supr`, `Inicio`, `Fin`, `RePág`, `AvPág`) están reservadas. En Linux y Windows, `⌘` equivale a `Ctrl`.

### Atajos globales de ventana

| Acción | Por defecto (`macOS` / `Linux y Windows`) |
| --- | --- |
| Paleta de comandos | `⌘K` / `Ctrl+K` |
| Guardar descripción | `⌘S` / `Ctrl+S` |
| Confirmar copia de trabajo (`@`) | `⌘↵` / `Ctrl+Enter` |
| Deshacer operación | `⌘Z` / `Ctrl+Z` |
| Rehacer operación | `⇧⌘Z` / `Ctrl+Shift+Z` |
| Enfocar entrada de revset | `⌘F` / `Ctrl+F` |
| Actualizar repositorio | `⌘R` / `Ctrl+R` |
| Alternar historial de operaciones | `⇧⌘O` / `Ctrl+Shift+O` |
| Alternar registro de comandos | `⌘L` / `Ctrl+L` |
| Alternar diff unificado / dividido | `⇧⌘D` / `Ctrl+Shift+D` |
| Git Fetch | *Sin asignar* *(configurable en Ajustes)* |
| Git Push | *Sin asignar* *(configurable en Ajustes)* |
| Abrir repositorio | `⌘O` / `Ctrl+O` |
| Abrir ajustes | `⌘,` / `Ctrl+,` |

### Atajos de una tecla en la lista de revisiones

| Acción | Tecla por defecto | Equivalente |
| --- | --- | --- |
| Mover selección abajo | `J` | Fila siguiente |
| Mover selección arriba | `K` | Fila anterior |
| Enfocar filtro de revset | `/` | Barra de revset |
| Ir a la copia de trabajo (`@`) | `G` | Seleccionar `@` |
| Nueva revisión hija | `N` | `jj new` |
| Editar revisión | `E` | `jj edit` |
| Fusionar en el padre | `S` | `jj squash` |
| Duplicar revisión | `D` | `jj duplicate` |
| Rebasar revisión | `⇧R` | Modal de rebase |
| Dividir revisión | `⇧S` | Selector de hunks (`jj split`) |
| Abandonar revisión | `A` | Diálogo de abandono |
| Describir revisión | `C` | Enfocar editor de descripción |
| Crear / mover marcador | `B` | Abrir pestaña Marcadores |
| Siguiente revisión en conflicto | `]` | Saltar al siguiente conflicto |
| Revisión anterior en conflicto | `[` | Saltar al conflicto anterior |
| Resolver conflictos | `X` | Abrir editor de conflictos |

---

## 7. Verificación, auto-actualizador y reportes de fallo opt-in

### Descargador verificado de `jj` (`internal/jjdl`)

- Solo acepta transporte **HTTPS** en la URL inicial y en todas las redirecciones.
- Comprueba el digest **SHA-256 fijado** en [`internal/jjdl/pins.go`](../internal/jjdl/pins.go) antes de extraer ningún archivo y rechaza entradas con `..`, rutas absolutas o symlinks.
- La release oficial `jj-vcs/jj` `v0.48.0` no publica archivos de atestación Sigstore independientes junto a los archivos `.tar.gz`/`.zip`, por lo que la integridad se valida mediante SHA-256 fijado sobre HTTPS y queda documentada en el archivo `NOTICE` instalado junto al binario.

### Auto-actualizador (`internal/updater`)

- Integra `mygo.Updater` con verificación Ed25519 + SHA-256 sobre manifiestos HTTPS de GitHub Releases y deltas binarios, limitado a un máximo de 1 comprobación cada 24 horas.
- En compilaciones sin firma o de desarrollo sin clave pública embebida, permanece deshabilitado (`Enabled() == false`) y el comando de actualización queda oculto sin realizar peticiones de red.

### Reporte de fallos opt-in (`internal/app/crash.go`, `internal/views/crashreport`)

- Ante un pánico o error fatal, `jj-cliente` guarda una traza redactada (sin secretos registrados ni credenciales en URLs) en el archivo local `crash.log` con permisos `0600`.
- **Cero telemetría automática:** no se envía nada en segundo plano. Si existe un `crash.log` pendiente en el siguiente arranque, el usuario puede **Ver** el registro local, pulsar **Abrir issue en GitHub** (abriendo la URL prellenada, redactada y truncada en el navegador solo tras pulsar el botón) o **Descartar** (eliminando `crash.log` del disco).
