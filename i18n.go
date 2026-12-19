package main

import (
	"fmt"
	"os"
	"strings"
)

// Supported languages. The first one is the default.
var languages = []string{"en", "es"}

var currentLang = "en"

// detectLang picks a language from the environment (LANG, LC_ALL, ...).
func detectLang() string {
	for _, v := range []string{"SSHTUI_LANG", "LC_ALL", "LC_MESSAGES", "LANG"} {
		if s := strings.ToLower(os.Getenv(v)); s != "" {
			for _, l := range languages {
				if strings.HasPrefix(s, l) {
					return l
				}
			}
		}
	}
	return "en"
}

func validLang(l string) bool {
	for _, x := range languages {
		if x == l {
			return true
		}
	}
	return false
}

func setLang(l string) {
	if validLang(l) {
		currentLang = l
	}
}

func nextLang() string {
	for i, l := range languages {
		if l == currentLang {
			return languages[(i+1)%len(languages)]
		}
	}
	return languages[0]
}

// T translates a key, falling back to English and then to the key itself.
func T(key string, args ...any) string {
	s, ok := messages[currentLang][key]
	if !ok {
		s, ok = messages["en"][key]
		if !ok {
			s = key
		}
	}
	if len(args) > 0 {
		return fmt.Sprintf(s, args...)
	}
	return s
}

var messages = map[string]map[string]string{
	"en": {
		"app.title":         "SSH TUI",
		"easy.panes":        "%d pane(s)",
		"vault.lock":        "Lock vault",
		"vault.unlock":      "Unlock vault",
		"vault.locked":      "Vault locked: the next password access asks for sudo / master password again",
		"menu.vault":        "Lock / unlock vault",
		"easy.split":        "Split",
		"easy.tab":          "Tab",
		"easy.zoom":         "Zoom",
		"easy.closesession": "Close session",
		"easy.on":           "Easy mode on (Ctrl+B e to hide the buttons)",
		"easy.off":          "Easy mode off",
		"easy.closed":       "Session closed (the layout is saved as \"last session\")",
		"easy.confirmclose": "Close the whole session (all tabs and connections)? (y/n)",
		"menu.easy":         "Easy mode (button bar)",
		"menu.copy":         "Copy selection",
		"menu.copyscreen":   "Copy visible screen",
		"menu.paste":        "Paste",
		"menu.copyfile":     "Copy file under cursor",
		"menu.pastefile":    "Paste file here",
		"menu.pastefilen":   "Paste file here: %s",
		"menu.trackcwd":     "Track current folder",
		"menu.copycontent":  "Copy file contents to clipboard",
		"menu.editfile":     "Edit file with local editor",
		"edit.noeditor":     "No editor found; set $EDITOR",
		"edit.toobig":       "File is larger than %s",
		"edit.binary":       "The file looks binary",
		"edit.editing":      "Editing %s with the local editor...",
		"edit.editorfailed": "The editor failed: %v",
		"edit.nochanges":    "No changes, nothing uploaded",
		"edit.saved":        "Saved %s on the server",
		"edit.conflict":     "%s changed on the server while you edited it. Overwrite it? (y/n)",
		"edit.declined":     "not uploaded",
		"edit.keptlocal":    "Not uploaded (%v). Your edited copy is in %s",
		"file.notconnected": "Not connected",
		"file.nosftp":       "The server does not offer SFTP",
		"file.isdir":        "That is a folder; only files can be copied",
		"file.notfound":     "No file with that name in the current folder",
		"file.looking":      "Looking for the file...",
		"file.copied":       "File copied: %s (%s). Right click in a pane > Paste file here",
		"file.failed":       "File error: %v",
		"file.srclost":      "The source connection is not available: %v",
		"file.progress":     "Pasting %s: %s of %s",
		"file.pasted":       "Pasted %s in %s",
		"file.toomany":      "Too many files with that name",
		"file.tracking":     "Folder tracking enabled in this shell (bash/zsh)",
		"menu.copymode":     "Copy mode (vim keys)",
		"menu.splith":       "Split left | right",
		"menu.splitv":       "Split top / bottom",
		"menu.zoom":         "Zoom / unzoom",
		"menu.close":        "Close pane",
		"menu.reconnect":    "Reconnect",
		"menu.newtab":       "New tab",
		"menu.savesession":  "Save session...",
		"status.insert":     "INSERT",
		"status.normal":     "NORMAL",
		"status.copy":       "COPY",
		"status.visual":     "VISUAL",
		"status.visualline": "V-LINE",
		"msg.copied":        "Copied %d characters",
		"msg.pasteempty":    "Clipboard is empty",
		"menu.hosts":        "Hosts",
		"menu.sessions":     "Saved sessions",
		"menu.language":     "Language",
		"menu.quit":         "Quit",
		"hosts.title":       "Hosts",
		"hosts.empty":       "No hosts yet. Press 'a' to add one.",
		"hosts.help":        "enter connect (new tab) • a add • e edit • d delete • s sessions • v vault • L language • esc back • q back/quit",
		"hosts.confirmdel":  "Delete host %q? (y/n)",
		"hosts.deleted":     "Host deleted",
		"hosts.saved":       "Host saved",
		"sessions.title":    "Saved sessions",
		"sessions.empty":    "No saved sessions. Use Ctrl+B s inside a workspace to save one.",
		"sessions.help":     "enter load • d delete • h hosts • L language • esc back",
		"sessions.last":     "Last session (auto-saved)",
		"sessions.saved":    "Session %q saved",
		"sessions.loaded":   "Session %q loaded",
		"sessions.deleted":  "Session deleted",
		"sessions.confirm":  "Delete session %q? (y/n)",
		"sessions.tabs":     "%d tab(s), %d pane(s)",
		"form.add":          "Add host",
		"form.edit":         "Edit host",
		"form.name":         "Name",
		"form.address":      "Address",
		"form.port":         "Port",
		"form.user":         "User",
		"form.password":     "Password",
		"form.keypath":      "Private key path (optional)",
		"form.passkeep":     "(empty = keep current)",
		"form.help":         "tab/↓ next • shift+tab/↑ prev • enter save • esc cancel",
		"form.required":     "Name, address and user are required",
		"form.badport":      "Invalid port",
		"picker.title":      "Choose a host",
		"picker.same":       "↻ Same host as current pane",
		"picker.help":       "type to filter • enter select • esc cancel",
		"picker.nohosts":    "No hosts. Press Ctrl+B h to manage hosts.",
		"input.tabname":     "Tab name",
		"input.sessionname": "Session name",
		"input.help":        "enter accept • esc cancel",
		"unlock.sudo":       "Administrator (sudo) authentication is required to access saved passwords.",
		"unlock.master":     "Master password",
		"unlock.masternew":  "Create a master password (protects your saved passwords)",
		"unlock.failed":     "Unlock failed: %v",
		"unlock.ok":         "Vault unlocked",
		"unlock.bad":        "Wrong master password",
		"status.prefix":     "PREFIX",
		"status.hint":       "Ctrl+B ? help",
		"status.scroll":     "SCROLL  ↑/↓ PgUp/PgDn • q exit",
		"status.zoom":       "ZOOM",
		"pane.connecting":   "Connecting to %s ...",
		"pane.connected":    "Connected",
		"pane.failed":       "Connection failed: %v",
		"pane.closed":       "Connection closed: %v",
		"pane.reconnect":    "Press 'r' to reconnect or Ctrl+B x to close the pane",
		"pane.hostmissing":  "Host no longer exists in your host list",
		"pane.nopass":       "Cannot decrypt the saved password",
		"pane.hostkey":      "Host key verification failed: %v",
		"pane.newhostkey":   "New host key added to known_hosts",
		"msg.closedlast":    "Workspace closed",
		"msg.langchanged":   "Language: %s",
		"msg.nohost":        "Select or add a host first",
		"msg.saveerr":       "Could not save: %v",
		"msg.toosmall":      "Terminal too small",
		"msg.nosplitroom":   "Not enough room to split",
		"help.title":        "Help (prefix = Ctrl+B)",
		"help.body": `Tabs
  c            new tab
  n / p        next / previous tab
  1-9          go to tab
  ,            rename tab
  &            close tab
Panes
  %  or  |     split left | right
  "  or  -     split top / bottom
  arrows       move focus
  o            next pane
  {  /  }      move pane to previous / next position
  Ctrl+arrows  resize pane (Alt+arrows too)
  z            zoom / unzoom
  x            close pane
  r            reconnect a dead pane
Copy and paste
  [            copy mode (vim keys)
  ]            paste
  .            context menu
Sessions
  s            save session and layout
  l            load a session
  h            manage hosts
  L            switch language
  d            detach (save and quit)
Other
  e            easy mode: button bar (on by default; hide/show)
  k            lock / unlock the vault (forget the password key)
  m            NORMAL mode (also Ctrl+Space)
  ?            this help
  Ctrl+B       (twice) send Ctrl+B to the remote
Modes (bottom right of the screen)
  INSERT       keys go to the remote (default)
  NORMAL       single keys: h j k l focus, H J K L resize, v split |,
               s split -, c tab, n p tabs, < > move pane, x close, z zoom, y copy mode,
               P paste, w save, o load, u vault, Space menu, i / Enter / Esc = INSERT
  COPY         h j k l w b 0 ^ $ g G Ctrl+u Ctrl+d move, v select,
               V select lines, y copy, q exit
Easy mode bar
  One footer line: split buttons, + Tab, Lock vault, (x) Close session.
  Each pane has a title bar like a window: ✥ move (drag it onto
  another pane to swap them), □ zoom, ✕ close.
Mouse
  drag                  select and copy
  double / triple click select word / line
  middle click          paste
  right click           context menu
  drag a divider        resize
  click tab or pane     select it
  wheel                 scrollback (arrows in vim/less)
  Shift                 select locally when the remote app uses the mouse

Passwords are encrypted. Accessing them needs sudo (Linux/macOS)
or the master password (Windows).

up/down scroll  •  any other key closes`,
	},
	"es": {
		"app.title":         "SSH TUI",
		"easy.panes":        "%d panel(es)",
		"vault.lock":        "Cerrar bóveda",
		"vault.unlock":      "Abrir bóveda",
		"vault.locked":      "Bóveda cerrada: el próximo acceso a contraseñas pedirá sudo / contraseña maestra otra vez",
		"menu.vault":        "Cerrar / abrir bóveda",
		"easy.split":        "Dividir",
		"easy.tab":          "Pestaña",
		"easy.zoom":         "Zoom",
		"easy.closesession": "Cerrar sesión",
		"easy.on":           "Modo fácil activado (Ctrl+B e para ocultar los botones)",
		"easy.off":          "Modo fácil desactivado",
		"easy.closed":       "Sesión cerrada (el layout quedó guardado como \"última sesión\")",
		"easy.confirmclose": "¿Cerrar toda la sesión (todas las pestañas y conexiones)? (y/n)",
		"menu.easy":         "Modo fácil (barra de botones)",
		"menu.copy":         "Copiar selección",
		"menu.copyscreen":   "Copiar pantalla visible",
		"menu.paste":        "Pegar",
		"menu.copyfile":     "Copiar archivo bajo el cursor",
		"menu.pastefile":    "Pegar archivo aquí",
		"menu.pastefilen":   "Pegar archivo aquí: %s",
		"menu.trackcwd":     "Rastrear carpeta actual",
		"menu.copycontent":  "Copiar contenido del archivo al portapapeles",
		"menu.editfile":     "Editar archivo con editor local",
		"edit.noeditor":     "No se encontró un editor; define $EDITOR",
		"edit.toobig":       "El archivo pesa más de %s",
		"edit.binary":       "El archivo parece binario",
		"edit.editing":      "Editando %s con el editor local...",
		"edit.editorfailed": "El editor falló: %v",
		"edit.nochanges":    "Sin cambios, no se subió nada",
		"edit.saved":        "Guardado %s en el servidor",
		"edit.conflict":     "%s cambió en el servidor mientras lo editabas. ¿Sobrescribir? (s/n)",
		"edit.declined":     "no se subió",
		"edit.keptlocal":    "No se subió (%v). Tu copia editada está en %s",
		"file.notconnected": "Sin conexión",
		"file.nosftp":       "El servidor no ofrece SFTP",
		"file.isdir":        "Es una carpeta; solo se copian archivos",
		"file.notfound":     "No hay un archivo con ese nombre en la carpeta actual",
		"file.looking":      "Buscando el archivo...",
		"file.copied":       "Archivo copiado: %s (%s). Clic derecho en un panel > Pegar archivo aquí",
		"file.failed":       "Error de archivo: %v",
		"file.srclost":      "La conexión de origen no está disponible: %v",
		"file.progress":     "Pegando %s: %s de %s",
		"file.pasted":       "Pegado %s en %s",
		"file.toomany":      "Demasiados archivos con ese nombre",
		"file.tracking":     "Rastreo de carpeta activado en este shell (bash/zsh)",
		"menu.copymode":     "Modo copia (teclas vim)",
		"menu.splith":       "Dividir izq | der",
		"menu.splitv":       "Dividir arriba / abajo",
		"menu.zoom":         "Zoom / quitar zoom",
		"menu.close":        "Cerrar panel",
		"menu.reconnect":    "Reconectar",
		"menu.newtab":       "Nueva pestaña",
		"menu.savesession":  "Guardar sesión...",
		"status.insert":     "INSERTAR",
		"status.normal":     "NORMAL",
		"status.copy":       "COPIA",
		"status.visual":     "VISUAL",
		"status.visualline": "V-LÍNEA",
		"msg.copied":        "Copiados %d caracteres",
		"msg.pasteempty":    "El portapapeles está vacío",
		"menu.hosts":        "Hosts",
		"menu.sessions":     "Sesiones guardadas",
		"menu.language":     "Idioma",
		"menu.quit":         "Salir",
		"hosts.title":       "Hosts",
		"hosts.empty":       "Aún no hay hosts. Presiona 'a' para agregar uno.",
		"hosts.help":        "enter conectar (nueva pestaña) • a agregar • e editar • d borrar • s sesiones • v bóveda • L idioma • esc volver • q volver/salir",
		"hosts.confirmdel":  "¿Borrar el host %q? (y/n)",
		"hosts.deleted":     "Host borrado",
		"hosts.saved":       "Host guardado",
		"sessions.title":    "Sesiones guardadas",
		"sessions.empty":    "No hay sesiones guardadas. Usa Ctrl+B s dentro del espacio de trabajo para guardar una.",
		"sessions.help":     "enter cargar • d borrar • h hosts • L idioma • esc volver",
		"sessions.last":     "Última sesión (guardado automático)",
		"sessions.saved":    "Sesión %q guardada",
		"sessions.loaded":   "Sesión %q cargada",
		"sessions.deleted":  "Sesión borrada",
		"sessions.confirm":  "¿Borrar la sesión %q? (y/n)",
		"sessions.tabs":     "%d pestaña(s), %d panel(es)",
		"form.add":          "Agregar host",
		"form.edit":         "Editar host",
		"form.name":         "Nombre",
		"form.address":      "Dirección",
		"form.port":         "Puerto",
		"form.user":         "Usuario",
		"form.password":     "Contraseña",
		"form.keypath":      "Ruta de llave privada (opcional)",
		"form.passkeep":     "(vacío = conservar actual)",
		"form.help":         "tab/↓ siguiente • shift+tab/↑ anterior • enter guardar • esc cancelar",
		"form.required":     "Nombre, dirección y usuario son obligatorios",
		"form.badport":      "Puerto inválido",
		"picker.title":      "Elige un host",
		"picker.same":       "↻ El mismo host del panel actual",
		"picker.help":       "escribe para filtrar • enter elegir • esc cancelar",
		"picker.nohosts":    "No hay hosts. Presiona Ctrl+B h para administrarlos.",
		"input.tabname":     "Nombre de la pestaña",
		"input.sessionname": "Nombre de la sesión",
		"input.help":        "enter aceptar • esc cancelar",
		"unlock.sudo":       "Se requiere autenticación de administrador (sudo) para acceder a las contraseñas guardadas.",
		"unlock.master":     "Contraseña maestra",
		"unlock.masternew":  "Crea una contraseña maestra (protege tus contraseñas guardadas)",
		"unlock.failed":     "Fallo al desbloquear: %v",
		"unlock.ok":         "Bóveda desbloqueada",
		"unlock.bad":        "Contraseña maestra incorrecta",
		"status.prefix":     "PREFIJO",
		"status.hint":       "Ctrl+B ? ayuda",
		"status.scroll":     "SCROLL  ↑/↓ RePág/AvPág • q salir",
		"status.zoom":       "ZOOM",
		"pane.connecting":   "Conectando a %s ...",
		"pane.connected":    "Conectado",
		"pane.failed":       "Falló la conexión: %v",
		"pane.closed":       "Conexión cerrada: %v",
		"pane.reconnect":    "Presiona 'r' para reconectar o Ctrl+B x para cerrar el panel",
		"pane.hostmissing":  "El host ya no existe en tu lista de hosts",
		"pane.nopass":       "No se pudo descifrar la contraseña guardada",
		"pane.hostkey":      "Falló la verificación de la llave del host: %v",
		"pane.newhostkey":   "Nueva llave de host agregada a known_hosts",
		"msg.closedlast":    "Espacio de trabajo cerrado",
		"msg.langchanged":   "Idioma: %s",
		"msg.nohost":        "Primero selecciona o agrega un host",
		"msg.saveerr":       "No se pudo guardar: %v",
		"msg.toosmall":      "Terminal demasiado pequeña",
		"msg.nosplitroom":   "No hay espacio suficiente para dividir",
		"help.title":        "Ayuda (prefijo = Ctrl+B)",
		"help.body": `Pestañas
  c            nueva pestaña
  n / p        pestaña siguiente / anterior
  1-9          ir a la pestaña
  ,            renombrar pestaña
  &            cerrar pestaña
Paneles
  %  o  |      dividir izq | der
  "  o  -      dividir arriba / abajo
  flechas      mover el foco
  o            siguiente panel
  {  /  }      mover panel a la posición anterior / siguiente
  Ctrl+flechas cambiar tamaño (también Alt+flechas)
  z            zoom / quitar zoom
  x            cerrar panel
  r            reconectar un panel caído
Copiar y pegar
  [            modo copia (teclas vim)
  ]            pegar
  .            menú contextual
Sesiones
  s            guardar sesión y layout
  l            cargar una sesión
  h            administrar hosts
  L            cambiar idioma
  d            separar (guardar y salir)
Otros
  e            modo fácil: barra de botones (activo por defecto; ocultar/mostrar)
  k            cerrar / abrir la bóveda (olvida la clave de contraseñas)
  m            modo NORMAL (también Ctrl+Espacio)
  ?            esta ayuda
  Ctrl+B       (dos veces) envía Ctrl+B al remoto
Modos (abajo a la derecha de la pantalla)
  INSERTAR     las teclas van al remoto (por defecto)
  NORMAL       teclas sueltas: h j k l foco, H J K L tamaño, v dividir |,
               s dividir -, c pestaña, n p pestañas, < > mover panel, x cerrar, z zoom,
               y modo copia, P pegar, w guardar, o cargar, u bóveda, Espacio menú,
               i / Enter / Esc = INSERTAR
  COPIA        h j k l w b 0 ^ $ g G Ctrl+u Ctrl+d mover, v seleccionar,
               V seleccionar líneas, y copiar, q salir
Barra del modo fácil
  Un solo renglón abajo: dividir, + Pestaña, Cerrar bóveda, (x) Cerrar sesión.
  Cada panel tiene barra de título como ventana: ✥ mover (arrástralo
  sobre otro panel para intercambiarlos), □ zoom, ✕ cerrar.
Mouse
  arrastrar                 seleccionar y copiar
  doble / triple clic       seleccionar palabra / línea
  clic medio                pegar
  clic derecho              menú contextual
  arrastrar un divisor      cambiar tamaño
  clic en pestaña o panel   seleccionarlo
  rueda                     historial (flechas en vim/less)
  Shift                     seleccionar local si la app remota usa el mouse

Las contraseñas se guardan cifradas. Acceder a ellas requiere sudo
(Linux/macOS) o la contraseña maestra (Windows).

arriba/abajo desplazan  •  cualquier otra tecla cierra`,
	},
}
