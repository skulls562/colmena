#!/bin/sh
# Desinstala Colmena instalada con install.sh. NO borra tus datos (/var/lib/colmena: servidores,
# mundos y cuentas) ni el usuario «colmena» salvo que lo pidas con --purge.
#
#   curl -fsSL https://github.com/skulls562/colmena/releases/latest/download/uninstall.sh | sudo sh
#   curl -fsSL https://github.com/skulls562/colmena/releases/latest/download/uninstall.sh | sudo sh -s -- --purge
#
# --purge borra además /var/lib/colmena, /etc/default/colmena y el usuario. No se puede deshacer.
# DESTDIR=/ruta desinstala de esa carpeta (para pruebas).
set -eu

DESTDIR=${DESTDIR:-}
BIN=/usr/local/bin/colmena
UNIT_DIR=/etc/systemd/system
DATA_DIR=/var/lib/colmena
UPDATE_DIR=/var/lib/colmena-update
ENV_FILE=/etc/default/colmena

say() { printf '%s\n' "$*"; }
die() { printf 'Error: %s\n' "$*" >&2; exit 1; }

main() {
	purge=0
	for arg in "$@"; do
		case "$arg" in
			--purge) purge=1 ;;
			-h | --help) sed -n '2,10p' "$0" 2>/dev/null || true; exit 0 ;;
			*) die "opción desconocida: $arg" ;;
		esac
	done
	[ "$(uname -s)" = Linux ] || die "este desinstalador es solo para Linux"
	[ -n "$DESTDIR" ] || [ "$(id -u)" -eq 0 ] || die "ejecútalo como administrador (sudo)"

	if [ -z "$DESTDIR" ] && [ -d /run/systemd/system ]; then
		# Si el paquete .deb/.rpm sigue instalado, quítalo con apt/dnf en vez de esto.
		systemctl disable --now colmena-update.path 2>/dev/null || true
		systemctl disable --now colmena 2>/dev/null || true
	fi
	rm -f "$DESTDIR$UNIT_DIR/colmena.service" "$DESTDIR$UNIT_DIR/colmena-update.service" "$DESTDIR$UNIT_DIR/colmena-update.path"
	rm -f "$DESTDIR$BIN" "$DESTDIR$BIN-anterior"
	rm -rf "$DESTDIR$UPDATE_DIR" # solo el estado de la última actualización
	if [ -z "$DESTDIR" ] && [ -d /run/systemd/system ]; then
		systemctl daemon-reload
	fi
	say "Colmena desinstalada (programa y servicio)."

	if [ "$purge" -eq 1 ]; then
		rm -rf "$DESTDIR$DATA_DIR"
		rm -f "$DESTDIR$ENV_FILE"
		if [ -z "$DESTDIR" ] && getent passwd colmena >/dev/null 2>&1; then
			userdel colmena 2>/dev/null || true
			getent group colmena >/dev/null 2>&1 && groupdel colmena 2>/dev/null || true
		fi
		say "Datos, configuración y usuario «colmena» borrados."
	else
		say "Tus datos se conservan en $DATA_DIR (y la configuración en $ENV_FILE)."
		say "Para borrarlos también: vuelve a ejecutar con --purge."
	fi
}

main "$@"
