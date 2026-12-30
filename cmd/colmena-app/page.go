package main

// browserArgs quita del motor lo que solo tiene sentido en un navegador: el rebote al llegar al borde y deslizar para ir
// atrás o adelante.
var browserArgs = []string{"--disable-features=ElasticOverscroll", "--overscroll-history-navigation=0"}

// pageScript se carga antes que cada página: sin rebote, y el menú del botón derecho solo donde sirve para copiar o pegar
// (un campo, o el texto seleccionado, como el de la consola).
const pageScript = `(() => {
	// El panel sabe que está dentro de la aplicación: Google se aprueba en el navegador y hay que volver aquí.
	globalThis.colmenaApp = true;
	const CAMPO = 'textarea, [contenteditable]:not([contenteditable="false"]), input:not([type="button"], [type="submit"], [type="checkbox"], [type="radio"], [type="range"], [type="file"], [type="color"])';
	const enSeleccion = (e) => {
		const s = getSelection();
		if (!s || s.isCollapsed) return false;
		return [...s.getRangeAt(0).getClientRects()].some((r) => e.clientX >= r.left && e.clientX <= r.right && e.clientY >= r.top && e.clientY <= r.bottom);
	};
	addEventListener('contextmenu', (e) => {
		if (!e.target?.closest?.(CAMPO) && !enSeleccion(e)) e.preventDefault();
	}, true);
	addEventListener('DOMContentLoaded', () => {
		for (const el of [document.documentElement, document.body]) el.style.overscrollBehavior = 'none';
	});
})();`
