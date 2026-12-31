#!/bin/sh
# Instala la central de un bot de Discord compartido en un servidor Linux con systemd. No se publica compilada: desde una
# copia del código (docs/BOT-COMPARTIDO.md),
#
#   sh scripts/build.sh
#   sudo COLMENA_BASE_URL=file://$PWD/dist COLMENA_BOT_ADDRESS=wss://equipo.red.ts.net/colmena sh dist/install-bot.sh
#
# Qué hace:
#   - copia colmena-bot y su unidad systemd y verifica su sha256 contra SHA256SUMS,
#   - crea el usuario de sistema «colmena-bot» (sin shell ni contraseña) y /var/lib/colmena-bot,
#   - la primera vez, crea la clave de la central y un archivo vacío para el token, que solo puede leer root,
#   - instala el servicio, y lo arranca si el token ya está puesto.
# No pide ni acepta el token, no toca el cortafuegos y no publica nada en Internet: eso lo haces tú (docs/BOT-COMPARTIDO.md).
# Repetirlo actualiza el programa y conserva la clave, los vínculos y el token.
#
# Variables:
#   COLMENA_BOT_ADDRESS=wss://…/colmena      dirección pública de la central (obligatoria la primera vez)
#   COLMENA_NO_START=1                       instala pero no inicia el servicio
#   COLMENA_BASE_URL=file://carpeta          dónde están los archivos y su SHA256SUMS (obligatoria; también https://)
#   DESTDIR=/ruta                            instala bajo esa carpeta en vez de /; para pruebas
set -eu

ADDRESS=${COLMENA_BOT_ADDRESS:-}
DESTDIR=${DESTDIR:-}
BIN=/usr/local/bin/colmena-bot
UNIT=/etc/systemd/system/colmena-bot.service
DATA_DIR=/var/lib/colmena-bot
CONF_DIR=/etc/colmena-bot
TOKEN=$CONF_DIR/discord-token
RUN_AS=colmena-bot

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

# as_bot ejecuta algo con el usuario de la central, para que los archivos sean suyos.
as_bot() {
	if [ -n "$DESTDIR" ]; then
		"$@"
	else
		runuser -u "$RUN_AS" -- "$@"
	fi
}

# check_dns avisa si los nombres los resuelve un equipo de la red de casa: la unidad no deja hablar con ella.
check_dns() {
	awk '$1 == "nameserver" && $2 !~ /^127\./ && $2 != "::1" { print $2 }' /etc/resolv.conf 2>/dev/null | while IFS= read -r dns; do
		case $dns in
			10.* | 192.168.* | 169.254.* | 172.1[6-9].* | 172.2[0-9].* | 172.3[01].* | 100.6[4-9].* | 100.[7-9][0-9].* | 100.1[01][0-9].* | 100.12[0-7].* | f[cd]* | fe80*)
				say "Aviso: este equipo usa $dns como DNS y la central no puede hablar con tu red. Permíteselo solo a ese:"
				say "    sudo systemctl edit colmena-bot     y escribe:  [Service]  y debajo:  IPAddressAllow=$dns" ;;
		esac
	done
}

main() {
	[ "$(uname -s)" = Linux ] || die "este instalador es solo para Linux"
	[ -n "$DESTDIR" ] || [ "$(id -u)" -eq 0 ] || die "ejecútalo como administrador (sudo)"
	BASE_URL=${COLMENA_BASE_URL:-}
	[ -n "$BASE_URL" ] || die "falta COLMENA_BASE_URL: la central no se publica compilada; compílala (docs/BOT-COMPARTIDO.md) y usa COLMENA_BASE_URL=file://\$PWD/dist"
	first=0
	[ -e "$DESTDIR$DATA_DIR/hub.json" ] || first=1
	if [ "$first" -eq 1 ] && [ -z "$ADDRESS" ]; then
		die "falta la dirección pública: COLMENA_BOT_ADDRESS=wss://equipo.red.ts.net/colmena"
	fi
	need curl
	need awk
	need install
	need sha256sum
	[ -n "$DESTDIR" ] || need runuser
	[ -n "$DESTDIR" ] || [ -d /run/systemd/system ] || die "este instalador necesita systemd"
	arch=$(detect_arch)

	PROTO='=https,file' # tampoco se aceptan redirecciones a http

	TMP=$(mktemp -d)
	trap 'rm -rf "$TMP"' EXIT INT TERM
	say "Copiando colmena-bot (linux/$arch) de $BASE_URL..."
	fetch SHA256SUMS
	verified "colmena-bot-linux-$arch"
	verified colmena-bot.service
	say "Huellas SHA-256 verificadas."

	if [ -z "$DESTDIR" ] && ! getent passwd "$RUN_AS" >/dev/null 2>&1; then
		nologin=/usr/sbin/nologin
		[ -x "$nologin" ] || nologin=/sbin/nologin
		[ -x "$nologin" ] || nologin=/bin/false
		useradd --system --user-group --home-dir "$DATA_DIR" --no-create-home --shell "$nologin" --comment "Bot de Colmena" "$RUN_AS"
	fi
	install -d -m 0755 "$DESTDIR$(dirname "$BIN")" "$DESTDIR$(dirname "$UNIT")"
	# Con otro nombre y renombrado: el programa en marcha no se puede sobrescribir.
	install -m 0755 "$TMP/colmena-bot-linux-$arch" "$DESTDIR$BIN.nuevo"
	mv -f "$DESTDIR$BIN.nuevo" "$DESTDIR$BIN"
	install -m 0644 "$TMP/colmena-bot.service" "$DESTDIR$UNIT"
	install -d -m 0700 "$DESTDIR$DATA_DIR" "$DESTDIR$CONF_DIR"
	[ -n "$DESTDIR" ] || chown "$RUN_AS:$RUN_AS" "$DATA_DIR"
	[ -e "$DESTDIR$TOKEN" ] || install -m 0600 /dev/null "$DESTDIR$TOKEN"
	chmod 0600 "$DESTDIR$TOKEN"

	if [ "$first" -eq 1 ]; then
		as_bot "$DESTDIR$BIN" init --data "$DESTDIR$DATA_DIR" --address "$ADDRESS" >/dev/null
	fi

	if [ -z "$DESTDIR" ]; then
		check_dns
		systemctl daemon-reload
		systemctl enable colmena-bot >/dev/null 2>&1
		if [ "${COLMENA_NO_START:-0}" != 1 ] && [ -s "$TOKEN" ]; then
			systemctl restart colmena-bot
		fi
	fi

	say ""
	as_bot "$DESTDIR$BIN" info --data "$DESTDIR$DATA_DIR"
	say ""
	if [ ! -s "$DESTDIR$TOKEN" ]; then
		say "Falta lo que solo puedes hacer tú (guía: docs/BOT-COMPARTIDO.md):"
		say "  1. Pega el token del bot en $TOKEN:   sudo nano $TOKEN"
		say "     No lo escribas nunca en una orden: quedaría en el historial y a la vista de otros usuarios."
		say "  2. Arranca la central:   sudo systemctl start colmena-bot"
		say "  3. Decide si la publicas en Internet. Este instalador no lo hace."
	fi
	say "Estado: systemctl status colmena-bot   |   Registro: journalctl -u colmena-bot -f"
	say "Desinstalar: sudo sh dist/uninstall-bot.sh"
}

main "$@"
