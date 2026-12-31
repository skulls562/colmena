#!/bin/sh
# Solo para CI (ci.yml): prueba en una máquina desechable con systemd que una Colmena instalada se actualiza de verdad, por
# la orden y desde el panel, y que vuelve a la anterior si la nueva no arranca. Modifica el equipo: no lo ejecutes en el tuyo.
#
# Uso, desde la raíz del repositorio: packaging/linux/prueba-actualizar.sh install|deb
#
# El programa publicado no tiene nada para pruebas. Aquí se compila una copia del código con otra clave pública en
# internal/update/colmena.pub, y GitHub se suplanta por fuera del programa: /etc/hosts, un certificado de prueba en el
# almacén del sistema y un servidor en otro espacio de red con una dirección de las de Internet (el actualizador rechaza
# las de este equipo y las privadas).
set -eu

mode=${1:-}
case $mode in install | deb) ;; *) echo "Uso: $0 install|deb" >&2; exit 1 ;; esac
[ "${GITHUB_ACTIONS:-}" = true ] || { echo "Error: solo para GitHub Actions: cambia /etc/hosts y los certificados del sistema" >&2; exit 1; }

arch=$(dpkg --print-architecture)
work=$(mktemp -d)
chmod 755 "$work"
web=$work/web
releases=$web/skulls562/colmena/releases/download
ip_web=11.99.0.2

die() { echo "Error: $*" >&2; exit 1; }
step() { echo; echo "== $*"; }

cleanup() {
	code=$?
	if [ "$code" -ne 0 ]; then
		sudo journalctl -u colmena -u colmena-update --no-pager -n 200 || true
		cat "$work/web.log" || true
	fi
	[ ! -f "$work/hosts" ] || sudo cp "$work/hosts" /etc/hosts
	sudo ip netns pids colmena-web 2>/dev/null | xargs -r sudo kill || true
	sudo ip netns del colmena-web 2>/dev/null || true
	exit "$code"
}
trap cleanup EXIT

step "Clave de firma de prueba y versiones"
go build -o "$work/minisign" aead.dev/minisign/cmd/minisign
"$work/minisign" -G -W -p "$work/prueba.pub" -s "$work/prueba.key" >/dev/null
mkdir "$work/src"
cp -a . "$work/src/"
cp "$work/prueba.pub" "$work/src/internal/update/colmena.pub"

# build <versión>: programa, paquete, unidades y huellas firmadas, como en una release.
build() {
	out=$releases/v$1
	mkdir -p "$out"
	(cd "$work/src" &&
		CGO_ENABLED=0 go build -trimpath -ldflags "-X main.version=$1" -o "$out/colmena-linux-$arch" ./cmd/colmena &&
		COLMENA_DIST="$out" VERSION="$1" GOARCH="$arch" nfpm package -f packaging/linux/nfpm.yaml -p deb -t "$out/colmena_${1}_$arch.deb" >/dev/null &&
		cp packaging/linux/install.sh packaging/linux/colmena.service packaging/linux/colmena-update.service \
			packaging/linux/colmena-update.path "$out/")
	(cd "$out" && sha256sum -- * >../sumas && mv ../sumas SHA256SUMS)
	"$work/minisign" -S -s "$work/prueba.key" -t "colmena $1" -m "$out/SHA256SUMS" >/dev/null
}
build 0.0.1
build 0.0.2
build 0.0.3
# La 0.0.4 pasa «version --check», que es lo que se prueba antes de ponerla, pero su servicio no arranca.
sed -i 's/^func serve(.*{$/&\n\tif version != "" {\n\t\treturn errors.New("version rota de prueba")\n\t}/' "$work/src/cmd/colmena/main.go"
grep -q "version rota de prueba" "$work/src/cmd/colmena/main.go" || die "no se pudo preparar la versión rota"
build 0.0.4

# publish <versión>...: lo que contesta la API de GitHub.
publish() {
	list=""
	for v in "$@"; do list="$list${list:+,}{\"tag_name\":\"v$v\"}"; done
	printf '[%s]' "$list" >"$web/repos/skulls562/colmena/releases"
}
mkdir -p "$web/repos/skulls562/colmena"
publish 0.0.1

step "Suplantar GitHub"
openssl req -x509 -newkey rsa:2048 -nodes -days 1 -subj "/CN=Colmena CI" -keyout "$work/ca.key" -out "$work/ca.crt" \
	-addext "basicConstraints=critical,CA:TRUE" -addext "keyUsage=critical,keyCertSign" 2>/dev/null
openssl req -newkey rsa:2048 -nodes -subj "/CN=github.com" -keyout "$work/web.key" -out "$work/web.csr" 2>/dev/null
printf 'subjectAltName=DNS:github.com,DNS:api.github.com\nextendedKeyUsage=serverAuth\n' >"$work/web.ext"
openssl x509 -req -in "$work/web.csr" -CA "$work/ca.crt" -CAkey "$work/ca.key" -CAcreateserial -days 1 \
	-extfile "$work/web.ext" -out "$work/web.crt" 2>/dev/null
sudo cp "$work/ca.crt" /usr/local/share/ca-certificates/colmena-ci.crt
sudo update-ca-certificates >/dev/null

sudo ip netns add colmena-web
sudo ip link add colmena-h type veth peer name colmena-w
sudo ip link set colmena-w netns colmena-web
sudo ip addr add 11.99.0.1/30 dev colmena-h
sudo ip link set colmena-h up
sudo ip netns exec colmena-web ip addr add "$ip_web/30" dev colmena-w
sudo ip netns exec colmena-web ip link set colmena-w up
cat >"$work/web.py" <<'PY'
import functools, http.server, ssl, sys

root, cert, key, address = sys.argv[1:]
handler = functools.partial(http.server.SimpleHTTPRequestHandler, directory=root)
server = http.server.ThreadingHTTPServer((address, 443), handler)
context = ssl.SSLContext(ssl.PROTOCOL_TLS_SERVER)
context.load_cert_chain(cert, key)
server.socket = context.wrap_socket(server.socket, server_side=True)
server.serve_forever()
PY
# El registro lo escribe quien ejecuta la prueba, no root.
# shellcheck disable=SC2024
sudo ip netns exec colmena-web python3 -I "$work/web.py" "$web" "$work/web.crt" "$work/web.key" "$ip_web" >"$work/web.log" 2>&1 &
cp /etc/hosts "$work/hosts"
echo "$ip_web github.com api.github.com" | sudo tee -a /etc/hosts >/dev/null
curl -fsS --retry 10 --retry-connrefused --retry-delay 1 https://api.github.com/repos/skulls562/colmena/releases >/dev/null

# serving <versión>: el programa puesto es ese, el servicio atiende con él y la web responde.
serving() {
	for _ in $(seq 60); do
		[ "$(sudo cat /run/colmena/listo 2>/dev/null)" = "$1" ] && break
		sleep 1
	done
	[ "$(sudo cat /run/colmena/listo)" = "$1" ] || die "no atiende la $1"
	"$bin" version | grep -q "^colmena $1 " || die "el programa instalado no es la $1: $("$bin" version)"
	curl -fsS http://127.0.0.1:8420/api/health >/dev/null
	echo "Atiende la $1."
}

# outcome <estado> <versión>: espera a que el ayudante termine y comprueba cómo lo contó.
outcome() {
	state=/var/lib/colmena-update/estado.json
	for _ in $(seq 420); do
		if [ -f "$state" ] && ! grep -q '"state":"running"' "$state"; then break; fi
		sleep 1
	done
	cat "$state"
	echo
	grep -q "\"state\":\"$1\"" "$state" || die "se esperaba el estado $1"
	grep -q "\"version\":\"$2\"" "$state" || die "se esperaba la versión $2"
}

step "Instalar la 0.0.1 ($mode)"
if [ "$mode" = deb ]; then
	bin=/usr/bin/colmena
	sudo dpkg -i "$releases/v0.0.1/colmena_0.0.1_$arch.deb"
else
	bin=/usr/local/bin/colmena
	sudo env "COLMENA_BASE_URL=file://$releases/v0.0.1" sh "$releases/v0.0.1/install.sh"
fi
serving 0.0.1
sudo -u colmena touch /var/lib/colmena/marca

step "0.0.1 a 0.0.2 con «colmena update»"
publish 0.0.1 0.0.2
sudo "$bin" update | tee "$work/update.log"
if [ "$mode" = deb ]; then
	pack=$(grep -o "/[^ ]*colmena_0\.0\.2_$arch\.deb" "$work/update.log") || die "no dijo qué paquete instalar"
	sudo apt-get install -y "$pack"
else
	sudo systemctl restart colmena
fi
serving 0.0.2

step "0.0.2 a 0.0.3 desde el panel"
publish 0.0.1 0.0.2 0.0.3
systemctl is-active --quiet colmena-update.path || die "no está el vigilante del panel"
# Lo que hace el panel: crear este archivo con la cuenta del servicio.
sudo -u colmena touch /run/colmena/actualizar
outcome ok 0.0.3
serving 0.0.3

step "Una 0.0.4 que no arranca: tiene que volver la 0.0.3"
publish 0.0.1 0.0.2 0.0.3 0.0.4
sudo rm /var/lib/colmena-update/estado.json
if sudo systemctl start colmena-update; then die "el ayudante no dio error con una versión que no arranca"; fi
outcome reverted 0.0.4
serving 0.0.3
sudo test -f /var/lib/colmena/marca || die "se perdieron los datos"

step "Todo correcto ($mode)"
