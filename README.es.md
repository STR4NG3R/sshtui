# sshtui

Gestor de conexiones SSH con interfaz TUI, estilo tmux (pestañas y paneles divididos).
SSH connection manager with a tmux-like TUI (tabs and split panes).

![Espacio de trabajo](docs/screenshots/workspace.png)

English, con más capturas y la descripción de cada función: [README.md](README.md).

## Instalar

Linux y macOS:

```sh
curl -fsSL https://raw.githubusercontent.com/STR4NG3R/sshtui/main/install.sh | sh
```

Descarga la última versión para tu sistema, verifica el checksum y la instala en `/usr/local/bin`
(con sudo si hace falta). Variables: `SSHTUI_VERSION=0.1.0`, `SSHTUI_INSTALL_DIR=~/.local/bin`.

Arch Linux con pacman: ver "Arch Linux (pacman package)" en [README.md](README.md)
(`packaging/aur/PKGBUILD` + `makepkg -si`). Windows: descarga el `.zip` de
[Releases](https://github.com/STR4NG3R/sshtui/releases).

* Conexión SSH nativa en Go (sin `ssh`/`sshpass` externos), terminal virtual propia.
* Pestañas, splits horizontal/vertical, zoom, scroll, redimensionado.
* Hosts con contraseña cifrada (AES-256-GCM) o llave privada.
* Sesiones: guarda y restaura pestañas + layout (sin contraseñas). Se autoguarda la última.
* Idiomas: inglés (por defecto) y español (`--lang es`, o tecla `L`).
* Linux, macOS y Windows.

## Uso

    make build && ./sshtui            # menú de hosts
    ./sshtui --restore                # restaura la última sesión
    ./sshtui --session mi-layout      # carga una sesión guardada
    ./sshtui --lang es                # idioma (se recuerda)
    ./sshtui --scrollback 1000        # líneas de historial por panel (100-100000, por defecto 5000; se recuerda)
    ./sshtui --control                # permite controlarlo con sshtui send-keys, capture-pane... (sshtui help)

En el menú de hosts: `a` agregar, `e` editar, `d` borrar, `enter` conectar, `s` sesiones, `L` idioma.

## Control desde scripts y agentes de IA

sshtui se puede manejar como tmux: `sshtui list-panes`, `send-keys`, `capture-pane`, `new-tab`,
`split-window`, más `wait` (espera un texto o el prompt) y `run` (escribe un comando e imprime solo su
salida). Arranca una instancia sin interfaz con `sshtui start-server`, o la TUI con `sshtui --control`
para ver lo que hace el agente.

```sh
sshtui start-server
sshtui new-tab web-prod && sshtui wait -p -T 20
sshtui run 'df -h /'
sshtui send-keys 'htop' Enter && sshtui capture-pane
```

El control está apagado por defecto: quien abra el socket puede escribir en todas tus sesiones. Todos los
comandos, los destinos (`-t`) y las notas de seguridad están en [docs/agents.md](docs/agents.md) (en inglés).

## Teclas (prefijo Ctrl+B)

| Tecla | Acción |
|---|---|
| `c` / `n` / `p` / `1-9` | nueva pestaña / siguiente / anterior / ir a |
| `,` / `&` | renombrar / cerrar pestaña |
| `%` (o `\|`) | dividir izquierda \| derecha |
| `"` (o `-`) | dividir arriba / abajo |
| flechas / `o` | mover foco / siguiente panel |
| Ctrl+flechas o Alt+flechas | redimensionar |
| `z` / `x` / `r` | zoom / cerrar panel / reconectar |
| `[` / `]` | modo copia / pegar |
| `m` / `.` | modo NORMAL / menú contextual |
| `s` / `l` / `h` | guardar sesión / cargar sesión / hosts |
| `L` / `d` / `?` | idioma / separar y salir (guarda) / ayuda |
| `Ctrl+B Ctrl+B` | envía Ctrl+B al remoto |

Al elegir host para un split o pestaña, la primera opción es "el mismo host del panel actual".
Cargar una sesión agrega sus pestañas después de las que ya estén abiertas.

### Archivos: copiar, cortar, pegar, eliminar, editar

![Hover sobre un nombre de archivo después de ls](docs/screenshots/hover.png)

Después de un `ls`, pasa el mouse sobre un nombre: los archivos y carpetas de la carpeta del shell se subrayan
(también nombres con espacios, con o sin comillas) y la barra de estado dice qué puedes hacer. Doble clic en una
carpeta hace `cd` a ella. Clic derecho en un nombre para las acciones de archivo:

![Acciones de archivo en el menú](docs/screenshots/filemenu.png)

* **Copiar** / **Cortar** un archivo o carpeta, luego clic derecho en cualquier panel, del mismo host u otro, y
  **Pegar** / **Mover**. Mover en el mismo servidor es un renombrado; entre servidores copia y elimina el original
  solo si la copia funcionó. Mover siempre pregunta antes.
* **Eliminar** pregunta antes y dice qué se va a borrar (en una carpeta, cuántos archivos y bytes). Los enlaces
  simbólicos se eliminan, nunca se siguen. Se rechazan `/`, carpetas de primer nivel como `/etc` y tu carpeta personal.

![Aviso de eliminar](docs/screenshots/delete.png)

También funciona con una selección en lugar del nombre bajo el mouse. Los archivos viajan
por SFTP a través de tus conexiones de sshtui, hacia la carpeta de ese panel. Nunca reemplaza un archivo existente:
la copia se llama `nombre (1).ext`. Las carpetas se copian con todo su contenido (se omiten los enlaces simbólicos); la barra de estado muestra cuántos archivos y bytes se van a transferir.

sshtui conoce la carpeta del shell mediante OSC 7, o de un prompt de bash como `user@host:~/dir$`. Si el prompt no
muestra la carpeta completa (por ejemplo el prompt de zsh por defecto en macOS, `vh@mac ~ %`), sshtui escribe una
línea para bash/zsh en el prompt vacío la primera vez que pasas el mouse por el panel. La línea se añade a
`PROMPT_COMMAND` / `precmd_functions` sin reemplazarlos, empieza con un espacio para no quedar en el historial y se
borra de la pantalla. "Rastrear carpeta actual" del menú hace lo mismo a mano. La entrada de pegar muestra la carpeta destino.
El servidor necesita el subsistema SFTP.

"Copiar archivo o carpeta bajo el cursor" también pone una copia local en el portapapeles del sistema como
archivo, para pegarlo en Thunar, Nautilus, Dolphin o Finder. Al revés también: copia archivos en tu gestor de
archivos, clic derecho en un panel y "Pegar … en …" para subirlos a esa carpeta. Las copias locales quedan en la
carpeta de caché del usuario (`~/.cache/sshtui/clipboard`, solo la última). Copiar una carpeta la descarga completa primero. En Linux necesita `wl-clipboard`
(Wayland) o `xclip` (X11).

Dos entradas más en el mismo menú: "Copiar contenido del archivo al portapapeles" (texto de hasta 1 MiB, a tu
portapapeles local) y "Editar archivo con editor local". Esta descarga el archivo a una carpeta temporal privada,
abre `$VISUAL` / `$EDITOR` y lo sube si lo cambiaste. Pregunta antes de sobrescribir si el archivo cambió en el
servidor mientras editabas, sube mediante un archivo temporal y renombrado, y conserva modo y dueño. Si la subida
falla, conserva tu copia editada y muestra su ruta. Hasta 5 MiB.

**Archivos de root.** Si una acción falla con "permiso denegado" (editar `/etc/hosts`, pegar en `/etc`, eliminar o
mover ahí), sshtui pide la contraseña del usuario remoto y la repite con `sudo`. La contraseña se guarda en memoria
para ese panel hasta que se desconecta, nunca en disco, y solo se envía a la entrada de sudo. Los datos de los archivos
nunca pasan por la entrada de sudo: sshtui los prepara por SFTP en una carpeta privada de tu home remoto
(`~/.sshtui-stage`) y root solo los copia o mueve. Los archivos editados se reescriben en su lugar, así que conservan
dueño y permisos; los pegados reciben el dueño de la carpeta destino. El usuario debe poder usar sudo en ese servidor.

## Modos (como vim)

La esquina inferior derecha muestra el modo actual.

| Modo | Cómo entrar | Teclas |
|---|---|---|
| INSERTAR | por defecto | todo va al remoto (Esc también, vim funciona normal) |
| NORMAL | `Ctrl+Espacio` o `Ctrl+B m` | `h j k l` foco, `H J K L` tamaño, `v` dividir izq\|der, `s` dividir arriba/abajo, `c` pestaña, `n p 1-9` pestañas, `x` cerrar panel, `X` cerrar pestaña, `z` zoom, `y` modo copia, `P` pegar, `w` guardar sesión, `o` cargar sesión, `m` hosts, `g` idioma, `Espacio` menú, `Q` salir. `i`, `Enter` o `Esc` vuelven a INSERTAR |
| COPIA | `Ctrl+B [` o `y` en NORMAL | `h j k l`, `w b`, `0 ^ $`, `g G`, `Ctrl+u/d`, `PgUp/PgDn`, `v` selección, `V` por líneas, `y` copiar (sin selección copia la línea), `q`/`Esc` salir |

`Ctrl+B` seguido de una tecla sigue funcionando desde cualquier modo (un solo comando).

## Mouse, copiar y pegar

* **Copiar**: arrastra en cualquier panel; se resalta y se copia al soltar. Doble clic = palabra,
  triple clic = línea. Arrastrar fuera del panel hace scroll.
* **Pegar**: clic medio, menú o `Ctrl+B ]`. (El pegado de tu terminal, p. ej. Ctrl+Shift+V, también funciona.)
* **Clic derecho**: menú contextual (copiar selección, copiar pantalla visible, pegar, modo copia,
  dividir, zoom, cerrar, reconectar, nueva pestaña, guardar sesión, hosts). Se maneja con el mouse o con
  flechas/Enter/Esc. Teclado: `Ctrl+B .` o `Espacio` en NORMAL.
* **Clics hacia el remoto**: si la aplicación remota activa el mouse (vim con `mouse=a`, tmux, htop, mc...)
  recibe clics, arrastres y rueda. Mantén **Shift** para seleccionar/usar el menú localmente en esos casos
  (si tu terminal captura Shift, usa el modo COPIA o el menú por teclado).
* Rueda: historial local (en vim/less sin mouse envía flechas); sobre la barra de pestañas cambia de pestaña.
* Arrastrar un divisor redimensiona (se guarda en el layout). Clic en pestaña/panel selecciona.
* **Portapapeles**: usa el del sistema (macOS, Windows y Linux con `xclip`, `xsel` o `wl-clipboard`).
  Si no hay herramienta, o si sshtui corre dentro de una sesión SSH, además emite OSC 52 (lo soportan
  la mayoría de terminales modernas). Siempre guarda un búfer interno, así pegar dentro de sshtui funciona.

## Seguridad de las contraseñas

* Las contraseñas se guardan cifradas con AES-256-GCM en `hosts.json` (0600).
* **Linux/macOS**: la clave está en `/etc/sshtui/<uid>.key`, propiedad de root (0600). Para leerla
  (al guardar un host con contraseña, conectar a uno que la tenga, o cargar una sesión) la app
  ejecuta `sudo`, así que sin autenticar con sudo las contraseñas no se pueden descifrar.
  Se pide una vez por ejecución; la clave queda solo en memoria.
  Si pierdes ese archivo, las contraseñas guardadas no se pueden recuperar.
* **Windows**: no hay sudo; se usa una contraseña maestra (scrypt) que se crea la primera vez.
* Llaves de host: trust-on-first-use contra `~/.ssh/known_hosts`; un cambio de llave se rechaza.
* Si un root tiene acceso a la máquina, puede leer la clave; esto protege contra lectura del
  archivo por otros procesos del mismo usuario, no contra root. Con el socket de control activo
  (`--control`, `start-server`), esos procesos sí pueden usar tus sesiones abiertas.
* Autenticación: contraseña, llave privada indicada (la contraseña guardada sirve de passphrase)
  o llaves por defecto de `~/.ssh` sin passphrase.

## Memoria

Medido con `docs/memory.sh` (servidor demo, terminal de 200x50, Linux amd64):

| Estado | RSS |
|---|---|
| Gestor de hosts, sin conexiones | 16 MiB |
| 1 panel conectado | 22 MiB |
| 4 paneles en 2 pestañas | 34 MiB |
| 4 paneles con el historial lleno, 5000 líneas cada uno (por defecto) | 167 MiB |
| 4 paneles con el historial lleno, `--scrollback 1000` | 72 MiB |

Casi toda la memoria es el historial: unos 30 MiB por panel cuando sus 5000 líneas están llenas. Los paneles que
imprimen poco se quedan cerca de 3 MiB cada uno. Para usar menos, baja el historial con `--scrollback N` (100-100000,
se guarda en `config.json` como `"scrollback"` y aplica a los paneles que se abran después).
`SSHTUI_ARGS="--scrollback 1000" docs/memory.sh` repite la medición.

## Archivos

`~/.config/sshtui/` (Linux), `~/Library/Application Support/sshtui/` (macOS), `%AppData%\sshtui\`
(Windows): `config.json`, `hosts.json`, `sessions.json`. Se puede cambiar con `SSHTUI_HOME`.

## Desarrollo

    make test      # pruebas (incluye un servidor SSH en proceso)
    make dist      # binarios para linux/macOS/windows en dist/
