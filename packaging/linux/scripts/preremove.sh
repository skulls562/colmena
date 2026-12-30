#!/bin/sh
# Antes de quitar el paquete. En una actualización no se toca el servicio (lo reinicia postinstall).
# deb: $1 = remove | upgrade ...   rpm: $1 = 0 (quitar) | 1 (actualizar)
set -e

case "$1" in
	remove | 0)
		if [ -d /run/systemd/system ]; then
			systemctl disable --now colmena-update.path colmena >/dev/null 2>&1 || true
		fi
		;;
esac
