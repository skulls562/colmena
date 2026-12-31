// Texto visible escrito fuera de src/lib/i18n: nadie lo traduciría. Las claves que faltan las cubre i18n-en.test.ts.
import { readdirSync, readFileSync } from 'node:fs';
import { fileURLToPath } from 'node:url';
import { parse } from 'svelte/compiler';
import ts from 'typescript';
import { describe, expect, it } from 'vitest';
import es from '../src/lib/i18n/es';

const SRC = fileURLToPath(new URL('../src/', import.meta.url));

/** Archivos con su propio camino de traducción, o que solo usa la maqueta. */
const SKIP = [
	/^lib\/i18n\//,
	/mock\w*\.ts$/i,
	/\.d\.ts$/,
	/\.test\.ts$/,
	/^lib\/minecraft\/actionsText\.en\.ts$/,
	/^lib\/minecraft\/catalog\.ts$/, // lo traduce actionsText.en (actions-en.test.ts)
	/^lib\/minecraft\/properties\.ts$/, // con servidor real pasa por tProp (i18n-catalog.test.ts)
	/^lib\/pwa\/notices\.ts$/ // trae su propio es/en
];

/** Marcas, siglas, unidades, teclas y órdenes: se escriben igual en los dos idiomas. */
const SAME = new Set([
	'Colmena', '· Colmena', 'by skulls', 'Google', 'Google Drive', 'Playit.gg', 'Java', '(Java', 'smtp.gmail.com', 'STARTTLS', 'TLS',
	'IP', 'TPS', '· TPS', 'MSPT', 'ms', 'MB', 'px', 'Aa', 'Enter', 'Esc', 'Ctrl K', 'journalctl -u colmena-update', 'tailscale serve --bg',
	'--listen 0.0.0.0:', '"%LOCALAPPDATA%\\Programs\\Colmena\\colmena-app.exe" --listen 0.0.0.0:',
	'& "C:\\Program Files\\Colmena\\colmena.exe" serve --public-url https://….ts.net --trust-proxy'
]);

/** Cadenas de código con aspecto español que no llegan a la pantalla o ya tienen su versión en inglés al lado. */
const CODE_OK = new Set([
	'Sin conexión con Colmena', // service worker: elige según navigator.language
	'Mi servidor ' // planner.ts: la rama inglesa está en la línea de arriba
]);

const SPANISH = /[áéíóúñ¿¡«»]|\b(el|la|los|las|una?|del?|que|para|con|sin|por|no se) \p{L}|^(Guardar|Cancelar|Cerrar|Eliminar|Borrar|Crear|Encender|Apagar|Servidor(es)?|Copias|Archivos|Jugadores|Mundo|Ajustes|Aceptar|Rechazar|Volver|Buscar|Nombre|Copiar)$/u;
const VISIBLE_ATTRS = new Set(['aria-label', 'aria-description', 'title', 'placeholder', 'alt', 'label']);

interface Node {
	type?: string;
	name?: string;
	data?: string;
	value?: unknown;
	[key: string]: unknown;
}

function markup(source: string, hit: (text: string) => void) {
	const walk = (node: unknown, visible: boolean) => {
		if (Array.isArray(node)) return node.forEach((n) => walk(n, visible));
		if (!node || typeof node !== 'object') return;
		const n = node as Node;
		if (n.type === 'Attribute') return walk(n.value, VISIBLE_ATTRS.has(n.name ?? ''));
		const text = (n.data ?? '').trim();
		if (n.type === 'Text' && /\p{L}{2}/u.test(text) && !SAME.has(text) && (visible || SPANISH.test(text))) hit(text);
		if (n.type === 'Literal' && typeof n.value === 'string' && SPANISH.test(n.value)) hit(n.value);
		if (n.type === 'TemplateElement') {
			const raw = (n.value as { cooked?: string }).cooked ?? '';
			if (SPANISH.test(raw)) hit(raw);
		}
		for (const child of Object.values(n)) if (child && typeof child === 'object') walk(child, visible);
	};
	walk((parse(source, { modern: true }) as unknown as { fragment: unknown }).fragment, true);
}

function code(source: string, hit: (text: string) => void) {
	const visit = (n: ts.Node) => {
		if ((ts.isStringLiteralLike(n) || ts.isTemplateHead(n) || ts.isTemplateMiddleOrTemplateTail(n)) && SPANISH.test(n.text) && !CODE_OK.has(n.text)) hit(n.text);
		ts.forEachChild(n, visit);
	};
	visit(ts.createSourceFile('x.ts', source, ts.ScriptTarget.Latest, true));
}

describe('nada visible se queda fuera del diccionario', () => {
	const files = readdirSync(SRC, { recursive: true, encoding: 'utf8' })
		.map((f) => f.replaceAll('\\', '/'))
		.filter((f) => /\.(svelte|ts)$/.test(f) && !SKIP.some((re) => re.test(f)));

	it('ningún componente ni módulo lleva texto escrito a mano', () => {
		expect(files.length).toBeGreaterThan(150);
		const found: string[] = [];
		for (const file of files) {
			const source = readFileSync(SRC + file, 'utf8');
			const hit = (text: string) => found.push(`${file}: ${JSON.stringify(text)}`);
			if (!file.endsWith('.svelte')) code(source, hit);
			else {
				markup(source, hit);
				for (const m of source.matchAll(/<script[^>]*>([\s\S]*?)<\/script>/g)) code(m[1], hit);
			}
		}
		expect(found, found.join('\n')).toEqual([]);
	});

	it('el español dice «servidor» y «pedir permiso para entrar», no «instancia» ni «portería»', () => {
		const old = Object.entries(es).filter(([, v]) => /instancia|porter[ií]a/i.test(v));
		expect(old).toEqual([]);
	});
});
