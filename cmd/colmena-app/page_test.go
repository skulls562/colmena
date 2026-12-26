package main

import (
	"os/exec"
	"strings"
	"testing"
)

// Se ejecuta el guion de verdad, con Node, sobre una página de mentira. Sin Node no hay cómo y se salta.
func TestPageScript(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("sin Node")
	}
	const page = `
const oyentes = {};
globalThis.addEventListener = (tipo, fn) => (oyentes[tipo] = fn);
let seleccion = null;
globalThis.getSelection = () => seleccion;
globalThis.document = { documentElement: { style: {} }, body: { style: {} } };
`
	const checks = `
const menu = (campo, x) => {
	let visto = true;
	oyentes.contextmenu({ target: { closest: () => campo }, clientX: x, clientY: 5, preventDefault: () => (visto = false) });
	return visto;
};
const igual = (v, q, que) => { if (v !== q) throw new Error(que + ': ' + v); };
igual(menu(null, 5), false, 'fondo');
igual(menu({}, 5), true, 'campo');
seleccion = { isCollapsed: false, getRangeAt: () => ({ getClientRects: () => [{ left: 0, right: 10, top: 0, bottom: 10 }] }) };
igual(menu(null, 5), true, 'sobre lo seleccionado');
igual(menu(null, 50), false, 'lejos de lo seleccionado');
oyentes.DOMContentLoaded();
igual(document.documentElement.style.overscrollBehavior + document.body.style.overscrollBehavior, 'nonenone', 'rebote');
`
	cmd := exec.Command(node, "-")
	cmd.Stdin = strings.NewReader(page + pageScript + checks)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
}
