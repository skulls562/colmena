#!/bin/sh
# Desinstala la central del bot compartido. NO borra su clave, sus vínculos (/var/lib/colmena-bot) ni el token
# (/etc/colmena-bot) salvo que lo pidas con --purge. Eso no se puede deshacer: habría que cambiar la clave pública en todas
# las Colmena y cada persona tendría que volver a unirse.
#
#   sudo sh dist/uninstall-bot.sh
#   sudo sh dist/uninstall-bot.sh --purge
#
# DESTDIR=/ruta desinstala de esa carpeta (para pruebas).
set -eu

DESTDIR=${DESTDIR:-}
BIN=/usr/local/bin/colmena-bot
UNIT=/etc/systemd/system/colmena-bot.service
DATA_DIR=/var/lib/colmena-bot
CONF_DIR=/etc/colmena-bot
RUN_AS=colmena-bot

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
		systemctl disable --now colmena-bot 2>/dev/null || true
	fi
	rm -f "$DESTDIR$UNIT" "$DESTDIR$BIN"
	if [ "$systemd" -eq 1 ]; then
		systemctl daemon-reload
	fi
	say "Central desinstalada (programa y servicio)."
	say "Si la publicaste en Internet, quítalo aparte: tailscale funnel status"
	if [ "$purge" -eq 0 ]; then
		say "Se conservan su clave y sus vínculos en $DATA_DIR y el token en $CONF_DIR. Para borrarlos: --purge"
		return
	fi
	rm -rf "$DESTDIR$DATA_DIR" "$DESTDIR$CONF_DIR"
	if [ -z "$DESTDIR" ] && getent passwd "$RUN_AS" >/dev/null 2>&1; then
		userdel "$RUN_AS" 2>/dev/null || true
	fi
	say "Clave, vínculos, token y usuario borrados. Anula también el token en el portal de Discord («Reset Token»)."
}

main "$@"
