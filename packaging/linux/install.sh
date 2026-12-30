#!/bin/sh
# Instala Colmena en Linux (systemd), con una línea:
#
#   curl -fsSL https://github.com/skulls562/colmena/releases/latest/download/install.sh | sudo sh
#
# Qué hace:
#   - comprueba la arquitectura (amd64 o arm64),
#   - descarga colmena y sus unidades de systemd de la release y verifica su sha256 contra SHA256SUMS,
#   - instala /usr/local/bin/colmena, el usuario de sistema «colmena» y /var/lib/colmena,
#   - instala y arranca la unidad systemd (escucha solo en 127.0.0.1:8420) y la que permite actualizar desde el panel.
#
# Variables opcionales:
#   COLMENA_VERSION=0.1.0   versión concreta (por defecto, la última)
#   COLMENA_REPO=dueño/repo repositorio de GitHub (por defecto skulls562/colmena)
#   COLMENA_LISTEN=...      dónde escuchar (por defecto 127.0.0.1:8420; solo se escribe si no existe /etc/default/colmena)
#   COLMENA_NO_START=1      instala pero no inicia el servicio
#   COLMENA_BASE_URL=...    otra dirección https:// (o file://carpeta) con los archivos de la release; para pruebas
#   DESTDIR=/ruta         instala bajo esa carpeta en vez de /; para pruebas y empaquetado
set -eu

REPO=${COLMENA_REPO:-skulls562/colmena}
VERSION=${COLMENA_VERSION:-latest}
LISTEN=${COLMENA_LISTEN:-127.0.0.1:8420}
DESTDIR=${DESTDIR:-}
BIN_DIR=/usr/local/bin
UNIT_DIR=/etc/systemd/system
DATA_DIR=/var/lib/colmena
UPDATE_DIR=/var/lib/colmena-update
ENV_FILE=/etc/default/colmena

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

sha256_of() {
	if command -v sha256sum >/dev/null 2>&1; then
		sha256sum "$1" | cut -d ' ' -f 1
	elif command -v shasum >/dev/null 2>&1; then
		shasum -a 256 "$1" | cut -d ' ' -f 1
	else
		die "falta sha256sum (o shasum) para verificar la descarga"
	fi
}

fetch() { # fetch <nombre> <destino>
	curl --proto "$PROTO" -fsSL --retry 3 --connect-timeout 15 -o "$2" "$BASE_URL/$1" || die "no se pudo descargar $BASE_URL/$1"
}

# verified <nombre>: lo descarga a $TMP/<nombre> y comprueba su huella contra SHA256SUMS.
verified() {
	fetch "$1" "$TMP/$1"
	expected=$(awk -v f="$1" '{ n = $2; sub(/^\*/, "", n) } n == f { print $1; exit }' "$TMP/SHA256SUMS")
	[ -n "$expected" ] || die "$1 no aparece en SHA256SUMS; no se instala"
	actual=$(sha256_of "$TMP/$1")
	[ "$actual" = "$expected" ] || die "la huella de $1 no coincide (esperada $expected, real $actual); no se instala"
}

main() {
	[ "$(uname -s)" = Linux ] || die "este instalador es solo para Linux"
	[ -n "$DESTDIR" ] || [ "$(id -u)" -eq 0 ] || die "ejecútalo como administrador: curl ... | sudo sh"
	case "$VERSION" in
		latest) ;;
		*[!A-Za-z0-9.+-]* | '') die "versión no válida: $VERSION" ;;
	esac
	case "$REPO" in
		*[!A-Za-z0-9._/-]* | */*/* | '' | /* | */) die "repositorio no válido: $REPO" ;;
	esac
	case "$LISTEN" in
		*[!]A-Za-z0-9.:[-]* | '') die "COLMENA_LISTEN no válido: $LISTEN" ;;
	esac
	need curl
	need awk
	need install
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

	say "Descargando Colmena ($VERSION, linux/$arch)..."
	fetch SHA256SUMS "$TMP/SHA256SUMS"
	verified "colmena-linux-$arch"
	verified colmena.service
	verified colmena-update.service
	verified colmena-update.path
	say "Huellas SHA-256 verificadas."

	# Las mismas unidades sirven a los paquetes .deb/.rpm (/usr/bin); aquí el binario va a /usr/local/bin.
	for unit in colmena colmena-update; do
		sed "s#^ExecStart=/usr/bin/colmena #ExecStart=$BIN_DIR/colmena #" "$TMP/$unit.service" >"$TMP/$unit.unit"
		grep -q "^ExecStart=$BIN_DIR/colmena " "$TMP/$unit.unit" || die "$unit.service no tiene el formato esperado"
	done

	have_systemd=0
	[ -d /run/systemd/system ] && have_systemd=1
	if [ "$have_systemd" -eq 1 ] && [ -z "$DESTDIR" ] && systemctl is-active --quiet colmena 2>/dev/null; then
		say "Colmena ya estaba en marcha: se actualiza y se reinicia (sus servidores se cierran limpiamente)."
		systemctl stop colmena
	fi

	if ! getent passwd colmena >/dev/null 2>&1; then
		nologin=/usr/sbin/nologin
		[ -x "$nologin" ] || nologin=/sbin/nologin
		[ -x "$nologin" ] || nologin=/bin/false
		[ -n "$DESTDIR" ] || useradd --system --user-group --home-dir "$DATA_DIR" --no-create-home \
			--shell "$nologin" --comment "Colmena, gestor de servidores de juegos" colmena
	fi

	install -d -m 0755 "$DESTDIR$BIN_DIR"
	install -m 0755 "$TMP/colmena-linux-$arch" "$DESTDIR$BIN_DIR/colmena"
	install -d -m 0700 "$DESTDIR$DATA_DIR"
	[ -n "$DESTDIR" ] || chown colmena:colmena "$DATA_DIR"

	if [ ! -e "$DESTDIR$ENV_FILE" ]; then
		install -d -m 0755 "$DESTDIR$(dirname "$ENV_FILE")"
		printf 'COLMENA_LISTEN=%s\nCOLMENA_ARGS=\n' "$LISTEN" >"$TMP/colmena.default"
		install -m 0644 "$TMP/colmena.default" "$DESTDIR$ENV_FILE"
	fi

	if [ "$have_systemd" -eq 1 ] || [ -n "$DESTDIR" ]; then
		install -d -m 0755 "$DESTDIR$UNIT_DIR"
		install -m 0644 "$TMP/colmena.unit" "$DESTDIR$UNIT_DIR/colmena.service"
		install -m 0644 "$TMP/colmena-update.unit" "$DESTDIR$UNIT_DIR/colmena-update.service"
		install -m 0644 "$TMP/colmena-update.path" "$DESTDIR$UNIT_DIR/colmena-update.path"
		if [ -z "$DESTDIR" ]; then
			systemctl daemon-reload
			systemctl enable colmena >/dev/null 2>&1
			# Se activa solo la primera vez, para respetar a quien lo desactive.
			if [ ! -d "$UPDATE_DIR" ]; then
				install -d -m 0755 "$UPDATE_DIR"
				systemctl enable --now colmena-update.path >/dev/null 2>&1
			fi
			if [ "${COLMENA_NO_START:-0}" != 1 ]; then
				systemctl restart colmena
			fi
		fi
	else
		say "Aviso: este sistema no usa systemd; se instaló el programa pero no el servicio."
		say "Ejecútalo a mano: sudo -u colmena $BIN_DIR/colmena serve --data $DATA_DIR"
	fi

	say ""
	say "Colmena instalada. Escucha en $(awk -F= '/^COLMENA_LISTEN=/ { print $2 }' "$DESTDIR$ENV_FILE")."
	say "Siguiente paso: crea el administrador, una de dos:"
	say "  a) desde este equipo, en el navegador: http://127.0.0.1:8420"
	say "  b) por terminal, con el servicio parado (systemctl stop colmena; al acabar, start):"
	say "     sudo -u colmena $BIN_DIR/colmena init --data $DATA_DIR"
	say "En un servidor remoto, usa un túnel:  ssh -L 8420:127.0.0.1:8420 usuario@servidor"
	say "Estado: systemctl status colmena   |   Registro: journalctl -u colmena -f"
	say "Desinstalar: curl -fsSL https://github.com/$REPO/releases/latest/download/uninstall.sh | sudo sh"
}

main "$@"
