#!/bin/sh
# Después de quitar el paquete. Nunca borra /var/lib/colmena ni el usuario «colmena»: son tus servidores y tus mundos.
# Para borrarlos a mano:  sudo rm -rf /var/lib/colmena && sudo userdel colmena
set -e

if [ -d /run/systemd/system ]; then
	systemctl daemon-reload >/dev/null 2>&1 || true
fi
