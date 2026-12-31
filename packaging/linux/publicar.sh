#!/bin/sh
# Prepara la carpeta que se publica en una release, con su SHA256SUMS. Es el único sitio con la lista de archivos: lo usan
# release.yml para publicar y ci.yml para probar el instalador contra esa misma carpeta.
#
# Uso: packaging/linux/publicar.sh <versión> <dist> <salida>
#   dist    lo que dejó scripts/build.sh o build.ps1 (trae además macOS, el relay, los .rpm...; eso no se publica)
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
	install.sh \
	uninstall.sh \
	colmena.service \
	colmena-update.service \
	colmena-update.path; do
	[ -f "$dist/$f" ] || { echo "Error: falta $f en $dist" >&2; exit 1; }
	cp "$dist/$f" "$out/"
done
(cd "$out" && sha256sum -- * >../SHA256SUMS.publicar && mv ../SHA256SUMS.publicar SHA256SUMS)
