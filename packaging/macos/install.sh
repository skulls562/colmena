#!/bin/sh
# Instala Colmena (beta) en macOS solo para tu usuario, sin administrador. Se ejecuta desde la carpeta descomprimida
# del paquete colmena-macos-<arm64|amd64>.tar.gz:
#
#   sh install.sh
#
# Deja el programa en ~/.local/bin/colmena y un agente de launchd que la arranca al iniciar sesión (solo escucha en
# 127.0.0.1). Repetirlo actualiza el programa y conserva tus datos.
#
# Variable opcional: COLMENA_LISTEN, dónde escuchar (por defecto 127.0.0.1:8420).
set -eu

LABEL=io.github.skulls562.colmena
LISTEN=${COLMENA_LISTEN:-127.0.0.1:8420}
BIN=$HOME/.local/bin/colmena
PLIST=$HOME/Library/LaunchAgents/$LABEL.plist
LOG_DIR=$HOME/Library/Logs/Colmena

say() { printf '%s\n' "$*"; }
die() { printf 'Error: %s\n' "$*" >&2; exit 1; }

# Para meter una ruta dentro del XML.
xml() { printf '%s' "$1" | sed 's/&/\&amp;/g; s/</\&lt;/g; s/>/\&gt;/g'; }

main() {
	[ "$(uname -s)" = Darwin ] || die "este instalador es solo para macOS"
	[ "$(id -u)" -ne 0 ] || die "ejecútalo con tu usuario, sin sudo"
	case "$LISTEN" in
		*[!]A-Za-z0-9.:[-]* | '') die "COLMENA_LISTEN no válido: $LISTEN" ;;
	esac
	src=$(cd "$(dirname "$0")" && pwd)
	[ -f "$src/colmena" ] || die "no está el programa «colmena» junto a este script: descomprime el paquete entero"
	# No se quita sola: saltarse Gatekeeper lo decides tú.
	if xattr -p com.apple.quarantine "$src/colmena" >/dev/null 2>&1; then
		die "macOS marcó la descarga como venida de Internet y Colmena no está firmada por Apple, así que no la dejaría arrancar.
Comprueba la huella del paquete (docs/INSTALACION.md) y, si coincide, quita la marca y repite:

  xattr -dr com.apple.quarantine \"$src\""
	fi
	case "$(uname -m)" in
		arm64 | x86_64) ;;
		*) die "arquitectura no compatible: $(uname -m)" ;;
	esac
	"$src/colmena" version >/dev/null || die "este programa no arranca en tu Mac: ¿bajaste el paquete de tu procesador (arm64 o amd64)?"

	stop
	mkdir -p "$(dirname "$BIN")" "$(dirname "$PLIST")" "$LOG_DIR"
	# Copia y renombra: macOS mata a un programa si se reescribe su archivo.
	cp "$src/colmena" "$BIN.nuevo"
	chmod 755 "$BIN.nuevo"
	mv -f "$BIN.nuevo" "$BIN"

	cat >"$PLIST" <<PLIST_END
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
	<key>Label</key>
	<string>$LABEL</string>
	<key>ProgramArguments</key>
	<array>
		<string>$(xml "$BIN")</string>
		<string>serve</string>
		<string>--listen</string>
		<string>$LISTEN</string>
	</array>
	<key>RunAtLoad</key>
	<true/>
	<key>KeepAlive</key>
	<dict>
		<key>SuccessfulExit</key>
		<false/>
	</dict>
	<!-- Al pararla, tiempo para que los servidores guarden sus mundos. -->
	<key>ExitTimeOut</key>
	<integer>90</integer>
	<key>ProcessType</key>
	<string>Interactive</string>
	<key>StandardOutPath</key>
	<string>$(xml "$LOG_DIR/colmena.log")</string>
	<key>StandardErrorPath</key>
	<string>$(xml "$LOG_DIR/colmena.log")</string>
</dict>
</plist>
PLIST_END

	start
	say "Colmena (beta) instalada y en marcha: http://$LISTEN"
	say "Registro: $LOG_DIR/colmena.log"
	say "Desinstalar: sh \"$src/uninstall.sh\""
}

# Para la que estuviera cargada y espera a que launchd la suelte.
stop() {
	for domain in "gui/$(id -u)" "user/$(id -u)"; do
		launchctl bootout "$domain/$LABEL" 2>/dev/null || continue
		i=0
		while launchctl print "$domain/$LABEL" >/dev/null 2>&1 && [ "$i" -lt 100 ]; do
			sleep 1
			i=$((i + 1))
		done
	done
}

# «gui» es la sesión gráfica; por SSH sin nadie dentro solo existe «user».
start() {
	launchctl bootstrap "gui/$(id -u)" "$PLIST" 2>/dev/null || launchctl bootstrap "user/$(id -u)" "$PLIST" ||
		die "launchd no quiso cargar $PLIST; arráncala a mano con: $BIN serve"
}

main "$@"
