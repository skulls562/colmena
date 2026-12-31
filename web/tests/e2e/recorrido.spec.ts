import { randomBytes } from 'node:crypto';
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

for (const [device, viewport] of [['escritorio', DESKTOP], ['móvil', MOBILE]] as const) {
	test(`las pantallas principales cargan bien en ${device}`, async () => {
		await page.setViewportSize(viewport);
		for (const path of ['/', '/hoy', '/jugadores', '/copias', '/archivos', '/nuevo', '/cuenta', '/admin', serverPath]) {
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
