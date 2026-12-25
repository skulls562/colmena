// Página «sin conexión» de Colmena: textos según el idioma guardado y reintento automático.
// No guarda ni envía nada; solo pregunta a /api/health si el servidor ya contesta.
(function () {
	var texts = {
		es: { t: 'Sin conexión con el servidor', d: 'Colmena no pudo contactar con tu servidor. Comprueba que está encendido y que tu teléfono tiene red; volveremos a intentarlo solos.', s: 'Reintentando…', r: 'Reintentar' },
		en: { t: 'No connection to the server', d: 'Colmena could not reach your server. Check that it is on and that your phone has a network; we will keep trying on our own.', s: 'Retrying…', r: 'Retry' }
	};
	var lang = 'es';
	try {
		var saved = localStorage.getItem('colmena.lang');
		lang = saved === 'en' || saved === 'es' ? saved : /^en/i.test(navigator.language || '') ? 'en' : 'es';
	} catch (e) {}
	var x = texts[lang];
	document.documentElement.lang = lang;
	document.getElementById('t').textContent = x.t;
	document.getElementById('d').textContent = x.d;
	document.getElementById('s').textContent = x.s;
	var button = document.getElementById('r');
	button.textContent = x.r;

	function retry() {
		fetch('/api/health', { cache: 'no-store', credentials: 'same-origin' })
			.then(function (res) { if (res.ok) location.reload(); })
			.catch(function () {});
	}
	button.addEventListener('click', function () { location.reload(); });
	window.addEventListener('online', retry);
	setInterval(retry, 5000);
})();
