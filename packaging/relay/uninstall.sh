#!/bin/sh
# Desinstala el relay de Colmena. NO borra su clave, su configuración ni sus cuentas
# (/var/lib/colmena-relay) salvo que lo pidas con --purge. Eso no se puede deshacer: todas las
# Colmena emparejadas tendrían que emparejarse otra vez.
#
#   curl -fsSL https://github.com/skulls562/colmena/releases/latest/download/uninstall-relay.sh | sudo sh
#   curl -fsSL https://github.com/skulls562/colmena/releases/latest/download/uninstall-relay.sh | sudo sh -s -- --purge
#
# DESTDIR=/ruta desinstala de esa carpeta (para pruebas).
set -eu

DESTDIR=${DESTDIR:-}
BIN=/usr/local/bin/colmena-relay
UNIT=/etc/systemd/system/colmena-relay.service
DATA_DIR=/var/lib/colmena-relay
RUN_AS=colmena-relay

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
	[ "$(uname -s)" = Linux ] || die "este desinstalador es solo para Linux"
	[ -n "$DESTDIR" ] || [ "$(id -u)" -eq 0 ] || die "ejecútalo como administrador (sudo)"
	systemd=0
	[ -z "$DESTDIR" ] && [ -d /run/systemd/system ] && systemd=1
	if [ "$systemd" -eq 1 ]; then
		systemctl disable --now colmena-relay 2>/dev/null || true
	fi
	rm -f "$DESTDIR$UNIT" "$DESTDIR$BIN"
	if [ "$systemd" -eq 1 ]; then
		systemctl daemon-reload
	fi
	say "Relay desinstalado (programa y servicio)."
	if [ "$purge" -eq 0 ]; then
		say "Se conservan su clave y sus cuentas en $DATA_DIR. Para borrarlas: --purge"
		return
	fi
	rm -rf "$DESTDIR$DATA_DIR"
	if [ -z "$DESTDIR" ] && getent passwd "$RUN_AS" >/dev/null 2>&1; then
		userdel "$RUN_AS" 2>/dev/null || true
	fi
	say "Clave, configuración, cuentas y usuario borrados."
}

main "$@"
