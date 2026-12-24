#!/bin/sh
# Después de instalar o actualizar el paquete: usuario de sistema, carpeta de datos y servicio.
set -e

if ! getent passwd colmena >/dev/null 2>&1; then
	nologin=/usr/sbin/nologin
	[ -x "$nologin" ] || nologin=/sbin/nologin
	[ -x "$nologin" ] || nologin=/bin/false
	useradd --system --user-group --home-dir /var/lib/colmena --no-create-home \
		--shell "$nologin" --comment "Colmena, gestor de servidores de juegos" colmena
fi

install -d -m 0700 -o colmena -g colmena /var/lib/colmena

if [ -d /run/systemd/system ]; then
	systemctl daemon-reload || true
	systemctl enable colmena >/dev/null 2>&1 || true
	# Instalación nueva: arranca. Actualización: reinicia solo si ya estaba en marcha.
	systemctl try-restart colmena >/dev/null 2>&1 || systemctl start colmena || true
fi
