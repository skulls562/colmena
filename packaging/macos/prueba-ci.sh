#!/bin/sh
# Prueba de humo en un Mac de CI: instala desde el paquete que se publicaría, comprueba que launchd arranca Colmena,
# que la relanza si muere y que al desinstalar se apaga y conserva los datos. Toca la cuenta de quien la ejecuta:
# no la uses en un Mac con una Colmena de verdad.
#
# Uso: packaging/macos/prueba-ci.sh <carpeta release>
set -eu

[ -n "${CI:-}" ] || { echo "Solo para CI: instala y borra en tu carpeta personal." >&2; exit 1; }
release=$(cd "$1" && pwd)
case "$(uname -m)" in
	arm64) arch=arm64 ;;
	*) arch=amd64 ;;
esac
url=http://127.0.0.1:8420
data=$HOME/.local/share/colmena
log=$HOME/Library/Logs/Colmena/colmena.log
work=$(mktemp -d)
status=0
trap 'status=$?; [ "$status" -eq 0 ] || cat "$log" 2>/dev/null || true; rm -rf "$work"' EXIT

up() { curl -fsS -o /dev/null --max-time 5 "$url/api/health"; }
wait_up() {
	i=0
	until up 2>/dev/null; do
		i=$((i + 1))
		[ "$i" -lt 60 ] || { echo "Colmena no respondió en $url" >&2; exit 1; }
		sleep 1
	done
}

(cd "$release" && shasum -a 256 -c SHA256SUMS)
tar -xzf "$release/colmena-macos-$arch.tar.gz" -C "$work"
dir=$work/colmena-macos-$arch

sh "$dir/install.sh"
wait_up
"$HOME/.local/bin/colmena" version

# Repetir el instalador actualiza encima.
sh "$dir/install.sh"
wait_up

# launchd la levanta si muere de golpe.
pkill -9 -f "$HOME/.local/bin/colmena serve"
sleep 2
wait_up

sh "$dir/uninstall.sh"
if up 2>/dev/null; then
	echo "Sigue respondiendo después de desinstalar" >&2
	exit 1
fi
test ! -e "$HOME/.local/bin/colmena"
test -f "$data/colmena.db"
sh "$dir/uninstall.sh" --purge
test ! -e "$data"
