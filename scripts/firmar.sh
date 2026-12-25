#!/bin/sh
# Firma SHA256SUMS con minisign 2 y deja SHA256SUMS.minisig2 al lado. Lo usa .github/workflows/release.yml.
#
# Uso: scripts/firmar.sh dist/SHA256SUMS <versión> [programa minisign]
#   MINISIGN_SECRET_KEY   contenido de minisign2.key
#   MINISIGN_PASSWORD     su contraseña
# Sin ninguna de las dos no firma y termina bien, con un aviso. Con una sola, falla. Guía: docs/FIRMA.md
set -eu
sums=$1 version=$2 minisign=${3:-minisign}
public=$(dirname "$0")/../internal/update/colmena.pub

if [ -z "${MINISIGN_SECRET_KEY:-}" ] && [ -z "${MINISIGN_PASSWORD:-}" ]; then
	echo "::warning::SHA256SUMS sale SIN FIRMAR: faltan los secretos MINISIGN_SECRET_KEY y MINISIGN_PASSWORD (docs/FIRMA.md)."
	exit 0
fi
if [ -z "${MINISIGN_SECRET_KEY:-}" ] || [ -z "${MINISIGN_PASSWORD:-}" ]; then
	echo "::error::Falta uno de los dos secretos: MINISIGN_SECRET_KEY o MINISIGN_PASSWORD (docs/FIRMA.md)." >&2
	exit 1
fi
# La clave que llevan los programas ya instalados tiene que ser la pareja de esta; si no, nadie podría actualizar.
if ! grep -v '^untrusted comment:' "$public" | grep -q '[^[:space:]]'; then
	echo "::error::Hay clave para firmar, pero internal/update/colmena.pub no tiene la pública (docs/FIRMA.md)." >&2
	exit 1
fi

umask 077
key=$(mktemp)
trap 'rm -f "$key"' EXIT
trap 'exit 1' INT TERM
# Al pegar la clave en la página de GitHub pueden colarse saltos de línea de Windows o líneas vacías.
printf '%s\n' "$MINISIGN_SECRET_KEY" | tr -d '\r' | sed '/^[[:space:]]*$/d' >"$key"
# La versión va dentro de lo firmado: «colmena update» rechaza una firma de otra versión.
printf '%s\n' "$MINISIGN_PASSWORD" | "$minisign" -S -s "$key" -p "$public" -t "colmena $version" -m "$sums"
"$minisign" -V -p "$public" -m "$sums"
