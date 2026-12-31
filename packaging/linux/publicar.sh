#!/bin/sh
# Prepara la carpeta que se publica en una release, con su SHA256SUMS. Es el único sitio con la lista de archivos: lo usan
# release.yml para publicar y ci.yml para probar el instalador contra esa misma carpeta.
#
# De macOS (beta) arma además un .tar.gz por arquitectura con el programa y los scripts de packaging/macos.
#
# Uso: packaging/linux/publicar.sh <versión> <dist> <salida>
#   dist    lo que dejó scripts/build.sh o build.ps1 (trae además el relay, la central del bot, los .rpm...; eso no se publica)
#   salida  carpeta nueva
# «colmena update» y los instaladores usan estos mismos nombres.
set -eu

[ $# -eq 3 ] || { echo "Uso: $0 <versión> <dist> <salida>" >&2; exit 1; }
version=$1 dist=$2 out=$3

mkdir "$out"
for f in \
	"colmena-$version-windows-amd64-setup.exe" \
	"colmena-$version-windows-amd64-portable.zip" \
	colmena-windows-amd64.exe \
	colmena-app-windows-amd64.exe \
	install.ps1 \
	uninstall.ps1 \
	integracion.ps1 \
	colmena.ico \
	"colmena_${version}_amd64.deb" \
	"colmena_${version}_arm64.deb" \
	colmena-linux-amd64 \
	colmena-linux-arm64 \
	colmena-darwin-amd64 \
	colmena-darwin-arm64 \
	install.sh \
	uninstall.sh \
	colmena.service \
	colmena-update.service \
	colmena-update.path; do
	[ -f "$dist/$f" ] || { echo "Error: falta $f en $dist" >&2; exit 1; }
	cp "$dist/$f" "$out/"
done

# Los sueltos de arriba son los que baja «colmena update»; el paquete es para instalar.
root=$(dirname "$0")/../..
stage=$(mktemp -d)
for arch in amd64 arm64; do
	name=colmena-macos-$arch
	mkdir "$stage/$name"
	cp "$dist/colmena-darwin-$arch" "$stage/$name/colmena"
	cp "$root/packaging/macos/install.sh" "$root/packaging/macos/uninstall.sh" "$root/LICENSE" "$root/THIRD_PARTY_LICENSES.md" "$stage/$name/"
	chmod 755 "$stage/$name/colmena" "$stage/$name/install.sh" "$stage/$name/uninstall.sh"
	tar -C "$stage" -czf "$out/$name.tar.gz" "$name"
done
rm -rf "$stage"

# En macOS no hay sha256sum en todas las versiones.
if ! command -v sha256sum >/dev/null 2>&1; then
	sha256sum() { shasum -a 256 "$@"; }
fi
(cd "$out" && sha256sum -- * >../SHA256SUMS.publicar && mv ../SHA256SUMS.publicar SHA256SUMS)
