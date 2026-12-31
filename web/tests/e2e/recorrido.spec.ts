import { randomBytes } from 'node:crypto';
import { readFile } from 'node:fs/promises';
import { expect, test, type Browser, type BrowserContext, type Page } from '@playwright/test';

// Un solo recorrido, en orden: cada paso usa lo que dejó el anterior. Las cuentas se inventan en cada pasada.
test.describe.configure({ mode: 'serial' });

const account = (prefix: string) => ({ name: `${prefix}${randomBytes(3).toString('hex')}`, password: randomBytes(12).toString('base64url') });
const owner = account('duena');
const friend = account('amigo');
const SERVER = 'Servidor de ejemplo';
const DESKTOP = { width: 1280, height: 800 };
const MOBILE = { width: 390, height: 844 };

let ctx: BrowserContext;
let page: Page;
let serverPath = '';
const errors: string[] = [];

// Respuestas que Chrome anota como error y son la API contestando como debe.
const EXPECTED = [
	/status of 404.*\/api\/instances\/[^/]+\/cover\?/, // servidor sin portada propia (components/Cover.svelte)
	/status of 409.*\/api\/cloud\/servers$/ // nube sin conectar (components/SyncServers.svelte)
];

/** Errores de la consola del navegador. Sin sesión, preguntar quién soy responde 401: tampoco cuenta. */
function watch(p: Page, anon = false) {
	p.on('console', (m) => {
		const line = `${m.text()} ${m.location().url}`;
		if (m.type() !== 'error' || (anon && /status of 401/.test(line)) || EXPECTED.some((x) => x.test(line))) return;
		errors.push(`${p.url()}: ${line}`);
	});
	p.on('pageerror', (e) => errors.push(`${p.url()}: ${e.message}`));
}

async function anonymous(browser: Browser) {
	const other = await browser.newContext();
	const p = await other.newPage();
	watch(p, true);
	return { other, p };
}

async function fillAccount(p: Page, who: { name: string; password: string }) {
	await p.getByLabel('Usuario', { exact: true }).fill(who.name);
	await p.getByLabel('Contraseña', { exact: true }).fill(who.password);
	await p.getByLabel('Repite la contraseña').fill(who.password);
}

test.beforeAll(async ({ browser }) => {
	ctx = await browser.newContext({ viewport: DESKTOP });
	page = await ctx.newPage();
	// La primera visita es sin sesión.
	watch(page, true);
});
test.afterAll(async () => {
	await ctx.close();
});
test.afterEach(() => {
	expect(errors.splice(0), 'errores en la consola del navegador').toEqual([]);
});

test('crea la primera cuenta sin aceptar el EULA', async () => {
	await page.goto('/');
	await expect(page).toHaveURL(/\/setup$/);
	await fillAccount(page, owner);
	await page.getByRole('button', { name: 'Crear cuenta y entrar' }).click();
	await page.getByRole('button', { name: 'Ahora no' }).click();
	await expect(page.getByRole('heading', { name: 'Aún no hay servidores' })).toBeVisible();
});

test('crea un servidor de prueba con el asistente', async () => {
	await page.goto('/nuevo');
	await page.getByRole('radio', { name: /Servidor de prueba/ }).check({ force: true });
	await page.getByRole('button', { name: 'Continuar' }).click();
	await page.getByLabel('Nombre', { exact: true }).fill(SERVER);
	await page.getByRole('button', { name: 'Continuar' }).click();
	await page.getByRole('button', { name: 'Crear servidor' }).click();
	const open = page.getByRole('link', { name: 'Abrir el servidor' });
	await expect(open).toHaveAttribute('aria-disabled', 'false');
	await open.click();
	await expect(page).toHaveURL(/\/i\/[^/]+$/);
	serverPath = new URL(page.url()).pathname;
});

test('enciende y usa la consola', async () => {
	await page.getByRole('button', { name: 'Encender' }).click();
	const log = page.getByRole('log');
	await expect(log).toContainText('Servidor listo');
	await page.getByRole('textbox', { name: 'Comando para el servidor' }).fill('say hola desde la prueba');
	await page.getByRole('button', { name: 'Enviar' }).click();
	await expect(log).toContainText('<Servidor> hola desde la prueba');
});

test('hace una copia', async () => {
	await page.getByRole('tab', { name: 'Copias' }).click();
	await expect(page.getByRole('heading', { name: 'Todavía no hay copias' })).toBeVisible();
	await page.getByRole('button', { name: 'Crear copia' }).first().click();
	const dialog = page.getByRole('dialog');
	if (await dialog.isVisible()) await dialog.getByRole('button', { name: 'Crear copia' }).click();
	await expect(page.getByRole('heading', { name: 'Todavía no hay copias' })).toBeHidden();
	const table = page.getByRole('table', { name: 'Copias de seguridad' });
	await expect(table.getByRole('button', { name: /^Acciones de Copia/ })).toBeVisible();
});

test('otra persona crea su cuenta y se le comparte el servidor', async ({ browser }) => {
	const { other, p } = await anonymous(browser);
	await p.goto('/registro');
	await fillAccount(p, friend);
	await p.getByRole('button', { name: 'Crear cuenta', exact: true }).click();
	await expect(p.getByRole('heading', { name: 'Aún no hay servidores' })).toBeVisible();

	await page.getByRole('tab', { name: 'Ajustes' }).click();
	await page.getByRole('button', { name: 'Compartir', exact: true }).click();
	const dialog = page.getByRole('dialog');
	await dialog.getByLabel(/^Usuario/).fill(friend.name);
	await dialog.getByRole('button', { name: 'Compartir', exact: true }).click();
	await expect(page.getByRole('region', { name: 'Personas' })).toContainText(friend.name);

	await p.goto(serverPath);
	await expect(p.getByRole('heading', { name: SERVER, level: 1 })).toBeVisible();
	await other.close();
});

test('entrar y salir', async ({ browser }) => {
	const { other, p } = await anonymous(browser);
	await p.goto('/login');
	await p.getByLabel('Usuario', { exact: true }).fill(owner.name);
	await p.getByLabel('Contraseña', { exact: true }).fill(owner.password);
	await p.getByRole('button', { name: 'Entrar', exact: true }).click();
	await expect(p.getByRole('navigation', { name: 'Servidores' }).getByRole('link', { name: new RegExp(SERVER) })).toBeVisible();
	await p.getByRole('button', { name: 'Cerrar sesión' }).first().click();
	await expect(p).toHaveURL(/\/login$/);
	await other.close();
});

test('presta un servidor, lo revisan, lo devuelven y vuelve a su sitio', async ({ browser }) => {
	const { other, p } = await anonymous(browser);
	for (const x of [page, p]) x.setDefaultTimeout(10_000);
	await p.goto('/login');
	await p.getByLabel('Usuario', { exact: true }).fill(friend.name);
	await p.getByLabel('Contraseña', { exact: true }).fill(friend.password);
	await p.getByRole('button', { name: 'Entrar', exact: true }).click();
	await expect(p.getByRole('navigation', { name: 'Servidores' }).getByRole('link', { name: new RegExp(SERVER) })).toBeVisible();

	// Viene apagado: ni amigos ni préstamo hasta que lo permite la dueña del equipo.
	await page.goto('/cuenta?seccion=conexiones');
	await expect(page.getByRole('heading', { name: 'Google', exact: false }).first()).toBeVisible();
	await expect(page.getByRole('region', { name: 'Amigos' })).toHaveCount(0);
	await page.goto('/admin?seccion=conexiones');
	await page.getByLabel('Permitir préstamos').check();
	await expect(page.getByText('Guardado').first()).toBeVisible();

	// Cada uno añade el código del otro.
	const code = async (who: Page) => {
		await who.goto('/cuenta?seccion=conexiones');
		return (await who.getByRole('region', { name: 'Amigos' }).locator('.code').textContent())!;
	};
	const add = async (who: Page, name: string, value: string) => {
		const card = who.getByRole('region', { name: 'Amigos' });
		await card.getByLabel('Nombre').fill(name);
		await card.getByLabel('Su código').fill(value);
		await card.getByRole('button', { name: 'Añadir' }).click();
		await expect(card.getByRole('listitem')).toContainText(name);
	};
	const [mine, theirs] = [await code(page), await code(p)];
	await add(page, 'Luis', theirs);
	await add(p, 'Ana', mine);

	// Se presta apagado y con un plugin dentro.
	await page.goto(serverPath);
	await page.getByRole('button', { name: 'Apagar' }).first().click();
	const sure = page.getByRole('dialog').getByRole('button', { name: 'Parar' }); // hay gente jugando
	await expect(sure.or(page.getByRole('button', { name: 'Encender' }).first())).toBeVisible();
	if (await sure.isVisible()) await sure.click();
	await expect(page.getByRole('button', { name: 'Encender' }).first()).toBeEnabled();
	const status = await page.evaluate(async (at) => {
		const made = await fetch(`/api${at}/files/mkdir`, { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: '{"path":"plugins"}' });
		const form = new FormData();
		form.append('file', new Blob(['PK un plugin']), 'casa.jar');
		return [made.status, (await fetch(`/api${at}/files/upload?path=plugins&overwrite=true`, { method: 'POST', body: form })).status];
	}, serverPath.replace('/i/', '/instances/'));
	expect(status.every((x) => x < 300), String(status)).toBe(true);
	await page.getByRole('tab', { name: 'Copias' }).click();
	const card = page.getByRole('region', { name: 'Prestar a otra persona' });
	await card.getByLabel('Para', { exact: true }).selectOption({ label: 'Luis' });
	await card.getByRole('button', { name: 'Prestar' }).click();
	await page.getByRole('dialog').getByRole('button', { name: 'Prestar' }).click();
	await expect(card).toContainText('Prestado a Luis');
	const save = async (who: Page) => {
		const [file] = await Promise.all([who.waitForEvent('download'), who.getByRole('region', { name: 'Prestar a otra persona' }).getByRole('button', { name: 'Descargar el archivo' }).click()]);
		expect(file.suggestedFilename()).toMatch(/\.colmena-prestamo$/);
		return { name: file.suggestedFilename(), mimeType: 'application/octet-stream', buffer: await readFile(await file.path()) };
	};
	const sent = await save(page);

	// Quien lo recibe tiene que decidir sobre el plugin antes de encenderlo.
	await p.goto('/nuevo');
	await p.getByText('Recibir un servidor de un amigo').click();
	await p.getByLabel(/^Archivo prestado/).setInputFiles(sent);
	const receive = (who: Page) => who.locator('details', { hasText: 'Archivo prestado' });
	await receive(p).getByLabel(/Acepto/).check();
	await receive(p).getByRole('button', { name: 'Recibir' }).click();
	await expect(p).toHaveURL(/\/i\/[^/]+$/);
	expect(new URL(p.url()).pathname).not.toBe(serverPath);
	await p.getByRole('button', { name: 'Revisar' }).click();
	const review = p.getByRole('dialog');
	await expect(review.getByRole('checkbox', { name: /plugins\/casa\.jar/ })).not.toBeChecked();
	await review.getByRole('checkbox', { name: /plugins\/casa\.jar/ }).check();
	// El sondeo trae la misma lista cada 5 s: no puede borrar lo marcado.
	await p.waitForResponse((r) => r.url().endsWith('/api/loans'));
	await expect(review.getByRole('checkbox', { name: /plugins\/casa\.jar/ })).toBeChecked();
	await review.getByRole('button', { name: /^Poner el marcado/ }).click();
	await expect(p.getByRole('button', { name: 'Revisar' })).toHaveCount(0);

	// Lo devuelve y vuelve a su sitio, sin nada que revisar: es el mismo plugin.
	await p.getByRole('tab', { name: 'Copias' }).click();
	const his = p.getByRole('region', { name: 'Prestar a otra persona' });
	await his.getByRole('button', { name: 'Devolver' }).click();
	await p.getByRole('dialog').getByRole('button', { name: 'Devolver' }).click();
	await expect(his).toContainText('Devuelto a Ana');
	const back = await save(p);
	await card.getByText('Recibir la devolución').click();
	await card.getByLabel(/^Archivo prestado/).setInputFiles(back);
	await receive(page).getByLabel(/Acepto/).check();
	await receive(page).getByRole('button', { name: 'Recibir' }).click();
	await expect(card).toBeHidden(); // lleva al servidor, a su primera pestaña
	expect(new URL(page.url()).pathname).toBe(serverPath);
	await page.getByRole('tab', { name: 'Copias' }).click();
	await expect(card).toContainText('Le mandas el servidor entero', { timeout: 20_000 });
	await expect(page.getByRole('button', { name: 'Encender' }).first()).toBeEnabled();
	await other.close();
});

for (const [device, viewport] of [['escritorio', DESKTOP], ['móvil', MOBILE]] as const) {
	test(`las pantallas principales cargan bien en ${device}`, async () => {
		await page.setViewportSize(viewport);
		for (const path of ['/', '/hoy', '/jugadores', '/copias', '/archivos', '/perfiles', '/nuevo', '/cuenta', '/admin', serverPath]) {
			await test.step(path, async () => {
				await page.goto(path);
				await expect(page.locator('main h1, main h2').first()).toBeVisible();
				// El WebSocket y las consultas de fondo impiden esperar a «sin red»: basta con que no quede nada cargando.
				await expect(page.locator('main [aria-busy="true"]')).toHaveCount(0);
				const width = await page.evaluate(() => [document.documentElement.scrollWidth, document.documentElement.clientWidth]);
				expect(width[0], `${path} se sale de ancho`).toBeLessThanOrEqual(width[1]!);
			});
		}
	});
}

// Perfiles de mods. Crear, renombrar y borrar van contra el programa de verdad; la tienda y los cambios de la lista se
// contestan aquí, porque el programa saldría a Internet a preguntar por cada mod.
test('arma un perfil arrastrando, con el dedo y con el teclado', async ({ browser }) => {
	const phone = await browser.newContext({ viewport: MOBILE, hasTouch: true, serviceWorkers: 'block' });
	const desk = await browser.newContext({ viewport: DESKTOP, serviceWorkers: 'block' });
	const mods = ['Lithium', 'Sodium', 'Iris'];
	type Item = { id: string; enabled: boolean };
	let kept: unknown[] = [];
	const fake = async (p: Page) => {
		watch(p, true);
		p.setDefaultTimeout(10_000);
		await p.route('**/api/minecraft/versions?*', (r) => r.fulfill({ json: { versions: [{ id: '1.21.4', stable: true, java_major: 21, released_at: null }], cached_at: '', offline: false } }));
		await p.route('**/api/minecraft/content/sources', (r) => r.fulfill({ json: [{ id: 'modrinth', name: 'Modrinth', available: true, needs_key: false, key_set: false, kinds: ['mod', 'plugin'] }] }));
		await p.route('**/api/minecraft/content/search?*', (r) =>
			r.fulfill({ json: { total: mods.length, hits: mods.map((name) => ({ id: name, source: 'modrinth', name, summary: name, author: 'alguien', downloads: 1, kind: 'mod', loaders: ['fabric'], mc_versions: ['1.21.4'], side: { client: 'optional', server: 'required' }, latest: { version: '1', dependencies: [] }, icon: '' })) } })
		);
		await p.route('**/api/minecraft/sets/*', async (r) => {
			const method = r.request().method();
			const body = method === 'PATCH' ? r.request().postDataJSON() : null;
			if (method === 'DELETE' || body?.name) return r.fallback();
			const real = await (await r.fetch({ method: 'GET', postData: undefined })).json();
			if (body) kept = body.items.map((i: Item) => ({ ...i, slug: i.id, name: i.id, version_id: '', version: '', icon: '' }));
			await r.fulfill({ json: { ...real, items: kept, count: kept.length } });
		});
		await p.goto('/login');
		await p.getByLabel('Usuario', { exact: true }).fill(owner.name);
		await p.getByLabel('Contraseña', { exact: true }).fill(owner.password);
		await p.getByRole('button', { name: 'Entrar', exact: true }).click();
		await expect(p).not.toHaveURL(/\/login$/);
	};
	const rows = (p: Page) => p.locator('[data-drop-row] .txt strong');

	const d = await desk.newPage();
	await fake(d);
	await d.goto('/perfiles');
	await d.getByRole('button', { name: 'Nuevo perfil' }).first().click();
	const dialog = d.getByRole('dialog');
	await dialog.getByLabel('Nombre del perfil').fill('Ligero');
	await dialog.getByRole('button', { name: 'Crear perfil' }).click();
	await expect(d.getByRole('heading', { name: 'Ligero', level: 1 })).toBeVisible();
	const editor = new URL(d.url()).pathname;
	await d.getByRole('button', { name: 'Renombrar' }).click();
	await d.getByRole('textbox', { name: 'Nombre del perfil' }).fill('Rápido');
	await d.getByRole('button', { name: 'Guardar cambios' }).click();
	await expect(d.getByRole('heading', { name: 'Rápido', level: 1 })).toBeVisible();

	// Con el ratón, de la tienda al perfil; y con el botón.
	await d.locator('.store li .grab').first().hover();
	await d.mouse.down();
	const column = (await d.locator('section[data-drop="profile"]').boundingBox())!;
	await d.mouse.move(column.x + column.width / 2, column.y + 120, { steps: 10 });
	await d.mouse.up();
	await expect(rows(d)).toHaveText(['Lithium']);
	await d.getByRole('button', { name: 'Añadir Sodium' }).click();
	await expect(rows(d)).toHaveText(['Lithium', 'Sodium']);

	// Con el teclado: bajar, desactivar y quitar.
	const handle = d.locator('[data-drop-row] [data-drag]').first();
	await handle.focus();
	await d.keyboard.press('ArrowDown');
	await expect(rows(d)).toHaveText(['Sodium', 'Lithium']);
	await expect(d.locator('[data-drop-row] [data-drag]').nth(1)).toBeFocused();
	await d.getByRole('switch', { name: 'Sodium activado' }).click();
	await expect(d.getByRole('switch', { name: 'Sodium activado' })).not.toBeChecked();
	await d.getByRole('button', { name: 'Quitar Lithium' }).click();
	await expect(rows(d)).toHaveText(['Sodium']);
	await expect(d.getByText('Guardando el perfil…')).toHaveCount(0);

	// Con el dedo, en el móvil: se suelta en la franja que aparece abajo.
	const m = await phone.newPage();
	await fake(m);
	await m.goto(editor);
	const cdp = await phone.newCDPSession(m);
	const touch = (type: 'touchStart' | 'touchMove' | 'touchEnd', x?: number, y?: number) => cdp.send('Input.dispatchTouchEvent', { type, touchPoints: x === undefined ? [] : [{ x, y: y! }] });
	const grab = m.getByRole('listitem').filter({ hasText: 'Iris' }).locator('[data-drag]');
	await grab.scrollIntoViewIfNeeded();
	const from = (await grab.boundingBox())!;
	await touch('touchStart', from.x + 20, from.y + 20);
	await touch('touchMove', from.x + 40, from.y + 40);
	const dock = m.getByText('Suelta aquí para añadir');
	await expect(dock).toBeVisible();
	await expect.poll(async () => (await dock.boundingBox())!.y + 60).toBeLessThan(MOBILE.height);
	const to = (await dock.boundingBox())!;
	await touch('touchMove', to.x + to.width / 2, to.y + to.height / 2);
	await touch('touchEnd');
	await m.getByRole('button', { name: 'Perfil 2' }).click();
	await expect(rows(m)).toHaveText(['Sodium', 'Iris']);

	await d.getByRole('button', { name: 'Borrar perfil' }).click();
	await d.getByRole('dialog').getByRole('button', { name: 'Borrar perfil' }).click();
	await expect(d.getByRole('heading', { name: 'Todavía no hay perfiles' })).toBeVisible();
	await phone.close();
	await desk.close();
});

// Exportar e importar contra el programa de verdad. Con el perfil vacío no hace falta preguntar nada a las tiendas.
test('exporta un perfil y lo vuelve a importar, eligiendo el archivo o soltándolo', async ({ browser }) => {
	const context = await browser.newContext({ viewport: DESKTOP, serviceWorkers: 'block' });
	const p = await context.newPage();
	watch(p, true);
	p.setDefaultTimeout(10_000);
	await p.route('**/api/minecraft/versions?*', (r) => r.fulfill({ json: { versions: [{ id: '1.21.4', stable: true, java_major: 21, released_at: null }], cached_at: '', offline: false } }));
	await p.goto('/login');
	await p.getByLabel('Usuario', { exact: true }).fill(owner.name);
	await p.getByLabel('Contraseña', { exact: true }).fill(owner.password);
	await p.getByRole('button', { name: 'Entrar', exact: true }).click();
	await expect(p).not.toHaveURL(/\/login$/);

	const dialog = p.getByRole('dialog');
	await p.goto('/perfiles');
	await p.getByRole('button', { name: 'Nuevo perfil' }).first().click();
	await dialog.getByLabel('Nombre del perfil').fill('Viajero');
	await dialog.getByRole('button', { name: 'Crear perfil' }).click();
	await expect(p.getByRole('heading', { name: 'Viajero', level: 1 })).toBeVisible();

	const [download] = await Promise.all([p.waitForEvent('download'), p.getByRole('link', { name: 'Exportar' }).click()]);
	expect(download.suggestedFilename()).toBe('Viajero.colmena.json');
	const chunks: Buffer[] = [];
	for await (const c of await download.createReadStream()) chunks.push(c as Buffer);
	const text = Buffer.concat(chunks).toString('utf8');
	expect(JSON.parse(text)).toEqual({ format: 'colmena-profile', version: 1, name: 'Viajero', software: 'fabric', mc_version: '1.21.4', items: [] });

	await p.getByRole('button', { name: 'Borrar perfil' }).click();
	await dialog.getByRole('button', { name: 'Borrar perfil' }).click();
	await expect(p.getByRole('heading', { name: 'Todavía no hay perfiles' })).toBeVisible();

	// Soltando el archivo sobre la página.
	const data = await p.evaluateHandle((body) => {
		const d = new DataTransfer();
		d.items.add(new File([body], 'viajero.colmena.json', { type: 'application/json' }));
		return d;
	}, text);
	await p.dispatchEvent('.profiles', 'drop', { dataTransfer: data });
	await expect(dialog.getByLabel('Nombre del perfil')).toHaveValue('Viajero');
	await dialog.getByRole('button', { name: 'Cancelar' }).click();

	// Eligiéndolo, y creando el perfil.
	const [chooser] = await Promise.all([p.waitForEvent('filechooser'), p.getByRole('button', { name: 'Importar' }).click()]);
	await chooser.setFiles({ name: 'viajero.colmena.json', mimeType: 'application/json', buffer: Buffer.from(text) });
	await dialog.getByRole('button', { name: 'Crear perfil' }).click();
	await expect(p.getByRole('heading', { name: 'Viajero', level: 1 })).toBeVisible();
	await p.getByRole('button', { name: 'Borrar perfil' }).click();
	await dialog.getByRole('button', { name: 'Borrar perfil' }).click();
	await expect(p.getByRole('heading', { name: 'Todavía no hay perfiles' })).toBeVisible();
	await context.close();
});
