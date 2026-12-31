#!/bin/sh
# Desinstala la Colmena que puso install.sh en macOS. NO borra tus datos (servidores, mundos y cuentas) salvo que lo
# pidas con --purge, que no se puede deshacer.
#
#   sh uninstall.sh [--purge]
set -eu

LABEL=io.github.skulls562.colmena
BIN=$HOME/.local/bin/colmena
PLIST=$HOME/Library/LaunchAgents/$LABEL.plist
LOG_DIR=$HOME/Library/Logs/Colmena
# La misma que elige el programa.
case ${XDG_DATA_HOME:-} in
	/*) DATA_DIR=$XDG_DATA_HOME/colmena ;;
	*) DATA_DIR=$HOME/.local/share/colmena ;;
esac

say() { printf '%s\n' "$*"; }
die() { printf 'Error: %s\n' "$*" >&2; exit 1; }

main() {
	purge=0
	for arg in "$@"; do
		case "$arg" in
			--purge) purge=1 ;;
			*) die "opción desconocida: $arg" ;;
		esac
	done
	[ "$(uname -s)" = Darwin ] || die "este desinstalador es solo para macOS"
	[ "$(id -u)" -ne 0 ] || die "ejecútalo con tu usuario, sin sudo"

	# Al descargar el agente, Colmena apaga los servidores guardando los mundos.
	for domain in "gui/$(id -u)" "user/$(id -u)"; do
		launchctl bootout "$domain/$LABEL" 2>/dev/null || continue
		i=0
		while launchctl print "$domain/$LABEL" >/dev/null 2>&1 && [ "$i" -lt 100 ]; do
			sleep 1
			i=$((i + 1))
		done
	done
	rm -f "$PLIST" "$BIN" "$BIN-anterior"
	say "Colmena desinstalada."

	if [ "$purge" -eq 1 ]; then
		rm -rf "$DATA_DIR" "$LOG_DIR"
		say "Datos borrados."
	else
		say "Tus datos se conservan en $DATA_DIR."
		say "Para borrarlos también: vuelve a ejecutar con --purge."
	fi
}

main "$@"
