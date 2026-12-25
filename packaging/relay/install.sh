#!/bin/sh
# Instala el relay de Colmena en un servidor Linux con systemd, con una línea:
#
#   curl -fsSL https://github.com/skulls562/colmena/releases/latest/download/install-relay.sh | sudo COLMENA_RELAY_DOMAIN=juegos.ejemplo.com sh
#
# Qué hace:
#   - descarga colmena-relay y su unidad systemd de la release y verifica su sha256 contra SHA256SUMS,
#   - crea el usuario de sistema «colmena-relay» (sin shell ni contraseña) y /var/lib/colmena-relay,
#   - la primera vez, crea la clave y la configuración del relay para tu dominio,
#   - instala y arranca el servicio. No toca el cortafuegos: la guía dice qué abrir (docs/RELAY.md).
# Repetirlo actualiza el programa y conserva la clave, la configuración y las cuentas.
#
# Variables:
#   COLMENA_RELAY_DOMAIN=juegos.ejemplo.com  dominio con comodín (obligatoria la primera vez)
#   COLMENA_RELAY_PUBLIC=host:puerto         dirección para las Colmena (por defecto relay.<dominio>:7443)
#   COLMENA_VERSION=0.1.0                    versión concreta (por defecto, la última)
#   COLMENA_REPO=dueño/repo                  repositorio de GitHub (por defecto skulls562/colmena)
#   COLMENA_NO_START=1                       instala pero no inicia el servicio
#   COLMENA_BASE_URL=...                     otra dirección https:// (o file://carpeta) con los archivos; para pruebas
#   DESTDIR=/ruta                            instala bajo esa carpeta en vez de /; para pruebas
set -eu

REPO=${COLMENA_REPO:-skulls562/colmena}
VERSION=${COLMENA_VERSION:-latest}
DOMAIN=${COLMENA_RELAY_DOMAIN:-}
PUBLIC=${COLMENA_RELAY_PUBLIC:-}
DESTDIR=${DESTDIR:-}
BIN=/usr/local/bin/colmena-relay
UNIT=/etc/systemd/system/colmena-relay.service
DATA_DIR=/var/lib/colmena-relay
RUN_AS=colmena-relay

say() { printf '%s\n' "$*"; }
die() { printf 'Error: %s\n' "$*" >&2; exit 1; }

need() { command -v "$1" >/dev/null 2>&1 || die "falta el programa «$1»"; }

detect_arch() {
	case "$(uname -m)" in
		x86_64 | amd64) echo amd64 ;;
		aarch64 | arm64) echo arm64 ;;
		*) die "arquitectura no compatible: $(uname -m) (solo amd64 y arm64)" ;;
	esac
}

fetch() { # fetch <nombre>: lo descarga a $TMP
	curl --proto "$PROTO" -fsSL --retry 3 --connect-timeout 15 -o "$TMP/$1" "$BASE_URL/$1" || die "no se pudo descargar $BASE_URL/$1"
}

verified() { # verified <nombre>: lo descarga y comprueba su huella contra SHA256SUMS
	fetch "$1"
	expected=$(awk -v f="$1" '{ n = $2; sub(/^\*/, "", n) } n == f { print $1; exit }' "$TMP/SHA256SUMS")
	[ -n "$expected" ] || die "$1 no aparece en SHA256SUMS; no se instala"
	actual=$(sha256sum "$TMP/$1" | cut -d ' ' -f 1)
	[ "$actual" = "$expected" ] || die "la huella de $1 no coincide (esperada $expected, real $actual); no se instala"
}

# as_relay ejecuta algo con el usuario del relay, para que los archivos sean suyos.
as_relay() {
	if [ -n "$DESTDIR" ]; then
		"$@"
	else
		runuser -u "$RUN_AS" -- "$@"
	fi
}

main() {
	[ "$(uname -s)" = Linux ] || die "este instalador es solo para Linux"
	[ -n "$DESTDIR" ] || [ "$(id -u)" -eq 0 ] || die "ejecútalo como administrador: curl ... | sudo COLMENA_RELAY_DOMAIN=... sh"
	case "$VERSION" in
		latest) ;;
		*[!A-Za-z0-9.+-]* | '') die "versión no válida: $VERSION" ;;
	esac
	case "$REPO" in
		*[!A-Za-z0-9._/-]* | */*/* | '' | /* | */) die "repositorio no válido: $REPO" ;;
	esac
	case "$DOMAIN$PUBLIC" in
		*[!]A-Za-z0-9.:[-]*) die "dominio o dirección no válidos: $DOMAIN $PUBLIC" ;;
	esac
	first=0
	[ -e "$DESTDIR$DATA_DIR/relay.json" ] || first=1
	if [ "$first" -eq 1 ] && [ -z "$DOMAIN" ]; then
		die "falta el dominio: curl ... | sudo COLMENA_RELAY_DOMAIN=juegos.ejemplo.com sh"
	fi
	need curl
	need awk
	need install
	need sha256sum
	[ -n "$DESTDIR" ] || need runuser
	[ -n "$DESTDIR" ] || [ -d /run/systemd/system ] || die "este instalador necesita systemd; sin él, sigue los pasos a mano de docs/RELAY.md"
	arch=$(detect_arch)

	PROTO='=https' # tampoco se aceptan redirecciones a http
	if [ -n "${COLMENA_BASE_URL:-}" ]; then
		BASE_URL=$COLMENA_BASE_URL
		PROTO='=https,file'
	elif [ "$VERSION" = latest ]; then
		BASE_URL="https://github.com/$REPO/releases/latest/download"
	else
		BASE_URL="https://github.com/$REPO/releases/download/v$VERSION"
	fi

	TMP=$(mktemp -d)
	trap 'rm -rf "$TMP"' EXIT INT TERM
	say "Descargando colmena-relay ($VERSION, linux/$arch)..."
	fetch SHA256SUMS
	verified "colmena-relay-linux-$arch"
	verified colmena-relay.service
	say "Huellas SHA-256 verificadas."

	if [ -z "$DESTDIR" ] && ! getent passwd "$RUN_AS" >/dev/null 2>&1; then
		nologin=/usr/sbin/nologin
		[ -x "$nologin" ] || nologin=/sbin/nologin
		[ -x "$nologin" ] || nologin=/bin/false
		useradd --system --user-group --home-dir "$DATA_DIR" --no-create-home --shell "$nologin" --comment "Relay de Colmena" "$RUN_AS"
	fi
	install -d -m 0755 "$DESTDIR$(dirname "$BIN")" "$DESTDIR$(dirname "$UNIT")"
	# Con otro nombre y renombrado: el programa en marcha no se puede sobrescribir.
	install -m 0755 "$TMP/colmena-relay-linux-$arch" "$DESTDIR$BIN.nuevo"
	mv -f "$DESTDIR$BIN.nuevo" "$DESTDIR$BIN"
	install -m 0644 "$TMP/colmena-relay.service" "$DESTDIR$UNIT"
	install -d -m 0700 "$DESTDIR$DATA_DIR"
	[ -n "$DESTDIR" ] || chown "$RUN_AS:$RUN_AS" "$DATA_DIR"

	if [ "$first" -eq 1 ]; then
		if [ -n "$PUBLIC" ]; then
			as_relay "$DESTDIR$BIN" init --data "$DESTDIR$DATA_DIR" --domain "$DOMAIN" --public "$PUBLIC"
		else
			as_relay "$DESTDIR$BIN" init --data "$DESTDIR$DATA_DIR" --domain "$DOMAIN"
		fi
	fi

	if [ -z "$DESTDIR" ]; then
		systemctl daemon-reload
		systemctl enable colmena-relay >/dev/null 2>&1
		if [ "${COLMENA_NO_START:-0}" != 1 ]; then
			systemctl restart colmena-relay
		fi
	fi

	say ""
	say "Relay instalado. Falta, si no lo hiciste ya (guía: docs/RELAY.md):"
	say "  1. DNS: un registro para relay.<dominio> y otro para *.<dominio>, los dos a la IP de este servidor."
	say "  2. Cortafuegos: abre los puertos TCP 25565 (jugadores) y 7443 (Colmena)."
	say "  3. Crea un código para emparejar tu Colmena:"
	say "       sudo -u $RUN_AS colmena-relay code create --label Casa"
	say "Estado: systemctl status colmena-relay   |   Registro: journalctl -u colmena-relay -f"
	say "Desinstalar: curl -fsSL https://github.com/$REPO/releases/latest/download/uninstall-relay.sh | sudo sh"
}

main "$@"
