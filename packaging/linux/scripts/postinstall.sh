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
	# Actualizar desde el panel: se activa solo la primera vez, para respetar a quien lo desactive.
	if [ ! -d /var/lib/colmena-update ]; then
		install -d -m 0755 /var/lib/colmena-update
		systemctl enable --now colmena-update.path >/dev/null 2>&1 || true
	fi
	# Instalación nueva: arranca. Actualización: reinicia solo si ya estaba en marcha.
	# deb: $1=configure y $2 vacío si es nueva. rpm: $1=1 si es nueva.
	# (try-restart de un servicio parado termina bien sin arrancarlo: no sirve para distinguirlo.)
	if [ "${1:-}" = "1" ] || { [ "${1:-}" = "configure" ] && [ -z "${2:-}" ]; }; then
		systemctl start colmena || true
	elif [ "${1:-}" = "2" ] || [ "${1:-}" = "configure" ]; then
		systemctl try-restart colmena >/dev/null 2>&1 || true
	fi
fi
