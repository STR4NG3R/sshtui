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

En el menú de hosts: `a` agregar, `e` editar, `d` borrar, `enter` conectar, `s` sesiones, `L` idioma.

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

### Copiar y pegar archivos entre paneles

Después de un `ls`, clic derecho sobre un nombre de archivo y "Copiar archivo bajo el cursor" (también funciona con
una selección). Luego clic derecho en cualquier panel, del mismo host u otro, y "Pegar archivo aquí". El archivo viaja
por SFTP a través de tus conexiones de sshtui, hacia la carpeta de ese panel. Nunca reemplaza un archivo existente:
la copia se llama `nombre (1).ext`. Solo se copian archivos, no carpetas.

sshtui conoce la carpeta del shell mediante OSC 7. Si el panel no la reporta, usa "Rastrear carpeta actual" del menú:
escribe una línea para bash/zsh en ese shell. Sin eso, los nombres se resuelven contra la carpeta personal.
El servidor necesita el subsistema SFTP.

Dos entradas más en el mismo menú: "Copiar contenido del archivo al portapapeles" (texto de hasta 1 MiB, a tu
portapapeles local) y "Editar archivo con editor local". Esta descarga el archivo a una carpeta temporal privada,
abre `$VISUAL` / `$EDITOR` y lo sube si lo cambiaste. Pregunta antes de sobrescribir si el archivo cambió en el
servidor mientras editabas, sube mediante un archivo temporal y renombrado, y conserva modo y dueño. Si la subida
falla, conserva tu copia editada y muestra su ruta. Hasta 5 MiB; sin sudo, así que falla con archivos que solo root puede escribir.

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
  archivo por otros procesos del mismo usuario, no contra root.
* Autenticación: contraseña, llave privada indicada (la contraseña guardada sirve de passphrase)
  o llaves por defecto de `~/.ssh` sin passphrase.

## Archivos

`~/.config/sshtui/` (Linux), `~/Library/Application Support/sshtui/` (macOS), `%AppData%\sshtui\`
(Windows): `config.json`, `hosts.json`, `sessions.json`. Se puede cambiar con `SSHTUI_HOME`.

## Desarrollo

    make test      # pruebas (incluye un servidor SSH en proceso)
    make dist      # binarios para linux/macOS/windows en dist/
