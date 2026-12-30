#!/bin/sh
# Después de quitar el paquete. Nunca borra /var/lib/colmena ni el usuario «colmena»: son tus servidores y tus mundos.
# Para borrarlos a mano:  sudo rm -rf /var/lib/colmena && sudo userdel colmena
set -e

# deb: $1 = remove | purge | upgrade ...   rpm: $1 = 0 (quitar) | 1 (actualizar)
case "${1:-}" in
	remove | purge | 0) rm -rf /var/lib/colmena-update ;; # solo el estado de la última actualización
esac

if [ -d /run/systemd/system ]; then
	systemctl daemon-reload >/dev/null 2>&1 || true
fi
