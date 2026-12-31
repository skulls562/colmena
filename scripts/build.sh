#!/bin/sh
# Compila Colmena y deja en dist/ todo lo compilado; de ahí, packaging/linux/publicar.sh elige lo que se publica:
#   - binarios: Windows amd64 (con su aplicación, colmena-app), Linux amd64/arm64 y, si compilan, macOS arm64/amd64
#   - la versión portable de Windows (zip)
#   - el relay (colmena-relay) y la central del bot compartido (colmena-bot) para Linux amd64/arm64, con sus instaladores
#   - los scripts de instalación (install.sh, colmena.service, install.ps1...)
#   - con --paquetes, los .deb y .rpm (necesita nfpm)
#   - SHA256SUMS con la huella de todo lo anterior
#
# Uso: scripts/build.sh [versión] [--paquetes]
#   COLMENA_DIST=otra/carpeta   cambia dónde se deja la salida (por defecto dist/)
#   COLMENA_GOOGLE_CLIENT_ID y COLMENA_GOOGLE_CLIENT_SECRET   credencial de Google que lleva colmena
#   COLMENA_GOOGLE_DESKTOP_CLIENT_ID y COLMENA_GOOGLE_DESKTOP_CLIENT_SECRET   la de «App de escritorio», para elegir la
#   cuenta sin código en este mismo equipo
#   COLMENA_DROPBOX_KEY y COLMENA_ONEDRIVE_CLIENT_ID   app key de Dropbox y client id de Microsoft de las copias en la nube
#   (docs/NUBES.md); no son secretos y sin ellos se pueden pegar en la propia Colmena
#   COLMENA_BOT_ADDRESS, COLMENA_BOT_KEY y COLMENA_BOT_INVITE   central del bot de Discord compartido (docs/BOT-COMPARTIDO.md)
#
# Si web/build existe, la interfaz va incluida; si no, sale con la página de reserva.
# El instalador de Windows (Inno Setup) solo se genera con scripts/build.ps1 -Instalador.
set -eu
cd "$(dirname "$0")/.."

die() { printf 'Error: %s\n' "$*" >&2; exit 1; }

version=0.1.0-dev
paquetes=0
for arg in "$@"; do
	case $arg in
		--paquetes) paquetes=1 ;;
		-*) die "opción desconocida: $arg" ;;
		*) version=$arg ;;
	esac
done
case $version in *[!A-Za-z0-9.+-]* | '') die "versión no válida: $version" ;; esac

dist=${COLMENA_DIST:-dist}
[ -f web/build/index.html ] || echo "Aviso: no hay web/build; se incluye la página de reserva." >&2
mkdir -p "$dist"
produced=""
add() { produced="$produced
$1"; }

sha256_of() {
	if command -v sha256sum >/dev/null 2>&1; then
		sha256sum "$1" | cut -d ' ' -f 1
	else
		shasum -a 256 "$1" | cut -d ' ' -f 1
	fi
}

# Las credenciales de Google solo van en colmena; sin ellas compila igual y no habrá botón de Google.
google=""
# add_google variables-de id-y-secreto, id, secreto, nombres en el paquete
add_google() {
	id=$2 secret=$3
	bad="$1_ID o $1_SECRET no son válidos (van los dos o ninguno)"
	case $id in *[!a-z0-9.-]*) die "$bad" ;; esac
	printf '%s\n' "$id" | grep -Eq '^[0-9]+-[a-z0-9]+\.apps\.googleusercontent\.com$' || die "$bad"
	case $secret in *[!A-Za-z0-9_-]* | '') die "$bad" ;; esac
	package=github.com/skulls562/colmena/internal/google
	google="$google -X $package.$4=$id -X $package.$5=$secret"
}
if [ -n "${COLMENA_GOOGLE_CLIENT_ID:-}${COLMENA_GOOGLE_CLIENT_SECRET:-}" ]; then
	add_google COLMENA_GOOGLE_CLIENT "${COLMENA_GOOGLE_CLIENT_ID:-}" "${COLMENA_GOOGLE_CLIENT_SECRET:-}" clientID clientSecret
else
	echo "Aviso: sin credencial de Google; «Entrar con Google» quedará oculto." >&2
fi
if [ -n "${COLMENA_GOOGLE_DESKTOP_CLIENT_ID:-}${COLMENA_GOOGLE_DESKTOP_CLIENT_SECRET:-}" ]; then
	add_google COLMENA_GOOGLE_DESKTOP_CLIENT "${COLMENA_GOOGLE_DESKTOP_CLIENT_ID:-}" "${COLMENA_GOOGLE_DESKTOP_CLIENT_SECRET:-}" \
		desktopClientID desktopClientSecret
else
	echo "Aviso: sin credencial de escritorio de Google; entrar con Google pedirá siempre un código." >&2
fi

# Las apps de Dropbox y OneDrive para las copias (sin secreto); sin ellas compila igual.
cloud=""
if [ -n "${COLMENA_DROPBOX_KEY:-}" ]; then
	printf '%s\n' "$COLMENA_DROPBOX_KEY" | grep -Eqx '[a-z0-9]{10,32}' || die "COLMENA_DROPBOX_KEY no es válida"
	cloud="$cloud -X github.com/skulls562/colmena/internal/cloudauth.dropboxKey=$COLMENA_DROPBOX_KEY"
fi
if [ -n "${COLMENA_ONEDRIVE_CLIENT_ID:-}" ]; then
	printf '%s\n' "$COLMENA_ONEDRIVE_CLIENT_ID" | grep -Eqx '[0-9a-fA-F]{8}(-[0-9a-fA-F]{4}){3}-[0-9a-fA-F]{12}' || die "COLMENA_ONEDRIVE_CLIENT_ID no es válido"
	cloud="$cloud -X github.com/skulls562/colmena/internal/cloudauth.onedriveClientID=$COLMENA_ONEDRIVE_CLIENT_ID"
fi

# La central del bot de Discord compartido, si se quiere incluir una (docs/BOT-COMPARTIDO.md). No es un secreto. Sin ella
# compila igual y el bot compartido no se ofrece.
bot=""
if [ -n "${COLMENA_BOT_ADDRESS:-}${COLMENA_BOT_KEY:-}${COLMENA_BOT_INVITE:-}" ]; then
	bad="COLMENA_BOT_ADDRESS, COLMENA_BOT_KEY o COLMENA_BOT_INVITE no son válidos (las dos primeras van juntas)"
	case "${COLMENA_BOT_ADDRESS:-}${COLMENA_BOT_KEY:-}${COLMENA_BOT_INVITE:-}" in *[!A-Za-z0-9:/._-]*) die "$bad" ;; esac
	printf '%s\n' "${COLMENA_BOT_ADDRESS:-}" | grep -Eqx 'wss://[a-z0-9][a-z0-9.-]*(:[0-9]{1,5})?/colmena' || die "$bad"
	printf '%s\n' "${COLMENA_BOT_KEY:-}" | grep -Eqx '[A-Za-z0-9_-]{43}' || die "$bad"
	printf '%s\n' "${COLMENA_BOT_INVITE:-}" | grep -Eqx '(https://discord\.gg/[A-Za-z0-9-]{2,64})?' || die "$bad"
	package=github.com/skulls562/colmena/internal/discord
	bot=" -X $package.hubAddress=$COLMENA_BOT_ADDRESS -X $package.hubKey=$COLMENA_BOT_KEY -X $package.hubInvite=${COLMENA_BOT_INVITE:-}"
fi

# 1. Binarios. Windows y Linux son obligatorios; macOS se intenta y se omite si no compila.
for target in windows/amd64 linux/amd64 linux/arm64 darwin/arm64 darwin/amd64; do
	os=${target%/*} arch=${target#*/}
	name=colmena-$os-$arch
	[ "$os" = windows ] && name=$name.exe
	log=$(mktemp)
	if CGO_ENABLED=0 GOOS=$os GOARCH=$arch go build -trimpath -ldflags "-s -w -X main.version=$version$google$cloud$bot" \
		-o "$dist/$name" ./cmd/colmena 2>"$log"; then
		add "$name"
		echo "$dist/$name"
	elif [ "$os" = darwin ]; then
		echo "Aviso: macOS ($arch) todavía no compila y se omite: $(head -n 1 "$log")" >&2
		rm -f "$dist/$name"
	else
		cat "$log" >&2
		rm -f "$log"
		die "falló la compilación para $target"
	fi
	rm -f "$log"
done

# La aplicación de Windows: sin consola.
name=colmena-app-windows-amd64.exe
CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -trimpath -ldflags "-s -w -H windowsgui" -o "$dist/$name" ./cmd/colmena-app ||
	die "falló la compilación de la aplicación de Windows"
add "$name"
echo "$dist/$name"

# El relay y la central del bot compartido son solo para servidores Linux.
for program in colmena-relay colmena-bot; do
	for arch in amd64 arm64; do
		name=$program-linux-$arch
		CGO_ENABLED=0 GOOS=linux GOARCH=$arch go build -trimpath -ldflags "-s -w -X main.version=$version" -o "$dist/$name" "./cmd/$program" ||
			die "falló la compilación de $program para linux/$arch"
		add "$name"
		echo "$dist/$name"
	done
done

# Los paquetes de macOS los arma publicar.sh, que corre en un sistema con permisos de ejecución de verdad.

# 2. Scripts de instalación (se verifican con SHA256SUMS igual que los binarios).
for f in packaging/linux/install.sh packaging/linux/uninstall.sh packaging/linux/colmena.service \
	packaging/linux/colmena-update.service packaging/linux/colmena-update.path \
	packaging/windows/install.ps1 packaging/windows/uninstall.ps1 \
	packaging/windows/integracion.ps1 packaging/windows/colmena.ico; do
	cp "$f" "$dist/$(basename "$f")"
	add "$(basename "$f")"
done
for program in relay bot; do
	cp "packaging/$program/install.sh" "$dist/install-$program.sh"
	cp "packaging/$program/uninstall.sh" "$dist/uninstall-$program.sh"
	cp "packaging/$program/colmena-$program.service" "$dist/colmena-$program.service"
	add "install-$program.sh"
	add "uninstall-$program.sh"
	add "colmena-$program.service"
done

# 3. Versión portable de Windows.
portable=colmena-$version-windows-amd64-portable
stage=$(mktemp -d)
mkdir "$stage/$portable"
cp "$dist/colmena-windows-amd64.exe" "$stage/$portable/colmena.exe"
cp "$dist/colmena-app-windows-amd64.exe" "$stage/$portable/colmena-app.exe"
cp LICENSE THIRD_PARTY_LICENSES.md "$stage/$portable/"
for f in Abrir-Colmena.cmd LEEME.txt; do # los .cmd y .txt de Windows llevan CRLF
	sed 's/\r$//; s/$/\r/' "packaging/windows/portable/$f" >"$stage/$portable/$f"
done
rm -f "$dist/$portable.zip"
zip_out=$(cd "$dist" && pwd)/$portable.zip
if command -v zip >/dev/null 2>&1; then
	(cd "$stage" && zip -qr -X "$zip_out" "$portable")
elif command -v python3 >/dev/null 2>&1; then
	(cd "$stage" && python3 -m zipfile -c "$zip_out" "$portable")
else
	die "falta «zip» (o python3) para crear la versión portable"
fi
rm -rf "$stage"
add "$portable.zip"
echo "$dist/$portable.zip"

# 4. Paquetes .deb y .rpm.
if [ "$paquetes" -eq 1 ]; then
	command -v nfpm >/dev/null 2>&1 || die "falta nfpm (https://nfpm.goreleaser.com/install/); instálalo o quita --paquetes"
	pkgdir=$(mktemp -d)
	# Nombres con guion (no «~»): GitHub cambia algunos signos al subir un archivo y SHA256SUMS dejaría de coincidir.
	for arch in amd64 arm64; do
		case $arch in amd64) rpmarch=x86_64 ;; arm64) rpmarch=aarch64 ;; esac
		for target in "colmena_${version}_$arch.deb" "colmena-$version.$rpmarch.rpm"; do
			fmt=${target##*.}
			COLMENA_DIST=$dist VERSION=$version GOARCH=$arch nfpm package -f packaging/linux/nfpm.yaml -p "$fmt" -t "$pkgdir/$target" >/dev/null
		done
	done
	for f in "$pkgdir"/*; do
		cp "$f" "$dist/$(basename "$f")"
		add "$(basename "$f")"
		echo "$dist/$(basename "$f")"
	done
	rm -rf "$pkgdir"
fi

# 5. Huellas SHA-256 («huella  nombre», como sha256sum -c).
sums=$dist/SHA256SUMS
: >"$sums"
printf '%s\n' "$produced" | sed '/^$/d' | LC_ALL=C sort | while IFS= read -r name; do
	printf '%s  %s\n' "$(sha256_of "$dist/$name")" "$name" >>"$sums"
done
echo "$sums"
