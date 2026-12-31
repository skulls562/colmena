import { readFileSync } from 'node:fs';
import { describe, expect, it } from 'vitest';
import { mcBarSections, MC_SECTIONS } from '../src/lib/minecraft/nav';

const read = (path: string) => readFileSync(new URL(path, import.meta.url), 'utf8');

describe('barra inferior de un servidor en el móvil', () => {
	it('cada sección está una sola vez: a la vista o en «Más»', () => {
		const { primary, rest } = mcBarSections(MC_SECTIONS);
		expect(primary).toEqual(['resumen', 'consola', 'jugadores', 'contenido']);
		expect([...primary, ...rest].sort()).toEqual([...MC_SECTIONS].sort());
	});
	it('no ofrece lo que la cuenta no alcanza', () => {
		expect(mcBarSections(['resumen', 'graficas'])).toEqual({ primary: ['resumen'], rest: ['graficas'] });
	});
});

// El acento lo elige cada cuenta: los colores salen de app.css y se miden en los dos temas.
const css = read('../src/app.css').replace(/\/\*[\s\S]*?\*\//g, '');
const lightBlocks: [number, number][] = [...css.matchAll(/@media \(prefers-color-scheme: light\) \{/g)].map((m) => {
	let depth = 1;
	let i = m.index + m[0].length;
	for (; depth; i++) depth += css[i] === '{' ? 1 : css[i] === '}' ? -1 : 0;
	return [m.index, i];
});
const rules = [...css.matchAll(/(:root[^{};]*)\{([^{}]*)\}/g)].map((m) => ({
	selector: m[1]!,
	light: lightBlocks.some(([a, b]) => m.index > a && m.index < b),
	vars: Object.fromEntries([...m[2]!.matchAll(/(--[\w-]+):\s*(#[0-9a-f]{6})\b/gi)].map((v) => [v[1]!, v[2]!]))
}));

function theme(accent: string, light: boolean): Record<string, string> {
	const mine = rules.filter((r) => (light || !r.light) && (!r.selector.includes('data-accent') || r.selector.includes(`'${accent}'`)));
	const rank = (r: (typeof rules)[number]) => (r.selector.includes('data-accent') ? 2 : 0) + (r.light ? 1 : 0);
	return Object.assign({}, ...mine.sort((a, b) => rank(a) - rank(b)).map((r) => r.vars));
}
const rgb = (hex: string) => [1, 3, 5].map((i) => parseInt(hex.slice(i, i + 2), 16));
const luminance = (c: number[]) =>
	c.map((v) => v / 255).map((v) => (v <= 0.04045 ? v / 12.92 : ((v + 0.055) / 1.055) ** 2.4)).reduce((s, v, i) => s + v * [0.2126, 0.7152, 0.0722][i]!, 0);
function contrast(a: number[], b: number[]) {
	const [hi, lo] = [luminance(a), luminance(b)].sort((x, y) => y - x);
	return (hi! + 0.05) / (lo! + 0.05);
}

describe.each(['miel', 'cesped', 'agua', 'lava', 'amatista'])('acento %s', (accent) => {
	it.each([false, true])('se lee (tema claro: %s)', (light) => {
		const v = theme(accent, light);
		const c = (name: string) => rgb(v[name]!);
		for (const surface of ['--card', '--canvas', '--well']) {
			expect(contrast(c('--accent'), c(surface)), `acento sobre ${surface}`).toBeGreaterThanOrEqual(3);
			expect(contrast(c('--accent-text'), c(surface)), `texto de acento sobre ${surface}`).toBeGreaterThanOrEqual(4.5);
		}
		expect(contrast(c('--on-accent'), c('--accent-fill'))).toBeGreaterThanOrEqual(4.5);
		// Fila elegida del lateral: texto normal sobre un 20 % de acento.
		const row = c('--accent').map((x, i) => x * 0.2 + c('--well')[i]! * 0.8);
		expect(contrast(c('--text'), row)).toBeGreaterThanOrEqual(4.5);
	});
});

describe('el verde fijo queda solo para «va bien»', () => {
	it('la sección elegida usa el acento de la cuenta', () => {
		const src = read('../src/lib/components/mc/McInstance.svelte');
		expect(src).not.toContain('--c-green');
		expect(src).toContain('color-mix(in srgb, var(--accent) 20%, var(--well))');
	});
});
