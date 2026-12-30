import { afterEach, describe, expect, it } from 'vitest';
import es from '../src/lib/i18n/es';
import en from '../src/lib/i18n/en';
import { detectLocale, getLocale, setLocale, t } from '../src/lib/i18n';
import { relativeTime, formatBytes } from '../src/lib/format';

afterEach(() => setLocale('es'));

const ph = (s: string) => [...s.matchAll(/\{(\w+)\}/g)].map((m) => m[1]).sort().join(',');

// Claves cuyo valor es igual en los dos idiomas (nombres propios, siglas, términos del juego que no se traducen).
// Son cognados o nombres que no se traducen: siglas (CPU, EULA), nombres propios (Nether, Playit.gg, Ollama, Anthropic),
// términos técnicos iguales en ambos idiomas (Software, Plugins, Mods, Datapacks, Modpack, Vanilla) y plantillas de solo marcadores.
const SAME_OK = new Set<string>([
	'lang.es',
	'google.title', // marca
	'rules.off', // «No» en los dos idiomas
	'lang.en',
	'cron.letter.6', // inicial de «sábado» y de «Saturday»: la misma letra
	'field.cpu',
	'level.info',
	'settings.simple',
	'wizard.no',
	'backups.reason.manual',
	'sched.markLabel',
	'mc.nav.pluginsShort',
	'mc.nav.modsShort',
	'mc.diff.normal',
	'mc.ov.software',
	'mc.console.levelNormal',
	'mc.opt.normal',
	'mc.ct.compatible',
	'mc.wd.dim.nether',
	'mc.wd.dim.end',
	'mc.wd.datapacks',
	'mc.wd.dpReplaceNamed',
	'mc.rs.banner',
	'mc.net.g.playit',
	'mc.net.g.vpn',
	'mc.net.rl.codePh',
	'mc.net.rl.kvRelay',
	'mc.act.adminTag',
	'admin.cf.console',
	'mc.set.simple',
	'mc.kind.vanilla',
	'mc.kind.modpack',
	'mc.cr.step.eula',
	'mc.cr.modsN',
	'mc.cr.modsNOne',
	'mc.cr.experimental',
	'mc.cr.sum.software',
	'console.nErrorsOne',
	'actg.discord',
	'actg.google',
	'actg.minecraft',
	'actg.modpack',
	'actg.playit',
	'actg.webhook'
]);

describe('inglés completo', () => {
	it('tiene exactamente el mismo conjunto de claves que el español', () => {
		const a = Object.keys(es).sort();
		const b = Object.keys(en).sort();
		expect(b.filter((k) => !(k in es)), 'sobran en inglés').toEqual([]);
		expect(a.filter((k) => !(k in en)), 'faltan en inglés').toEqual([]);
	});

	it('los marcadores {x} coinciden clave por clave', () => {
		const bad = Object.keys(es).filter((k) => ph((es as Record<string, string>)[k]) !== ph((en as Record<string, string>)[k] ?? ''));
		expect(bad).toEqual([]);
	});

	it('ningún valor está vacío', () => {
		expect(Object.entries(en).filter(([, v]) => !v?.trim()).map(([k]) => k)).toEqual([]);
	});

	it('ningún valor inglés es idéntico al español salvo la lista corta justificada', () => {
		const same = Object.keys(es).filter((k) => (es as Record<string, string>)[k] === (en as Record<string, string>)[k]);
		const allowed = same.filter((k) => SAME_OK.has(k));
		const offenders = same.filter((k) => !allowed.includes(k));
		expect(offenders, offenders.map((k) => `${k}: ${(es as Record<string, string>)[k]}`).join('\n')).toEqual([]);
		// La lista de excepciones es corta.
		expect(allowed.length).toBeLessThan(50);
	});

	it('ningún texto inglés conserva palabras españolas evidentes', () => {
		const spanish = /\b(servidor(es)?|instancia(s)?|copia(s)? de seguridad|contraseña|jugador(es)?|cerrar|guardar|cancelar|eliminar|portería|mundo(s)?)\b|[¿¡ñ]/i;
		const hits = Object.entries(en).filter(([k]) => !k.startsWith('lang.')).filter(([, v]) => spanish.test(v ?? '')).map(([k, v]) => `${k}: ${v}`);
		expect(hits).toEqual([]);
	});

	it('usa el inglés al cambiar de idioma y el singular con n = 1', () => {
		setLocale('en');
		expect(getLocale()).toBe('en');
		expect(t('common.close')).toBe('Close');
		expect(t('mc.ov.someWarn', { n: 1 })).not.toBe(t('mc.ov.someWarn', { n: 3 }));
		expect(t('mc.ov.someWarn', { n: 1 })).toMatch(/^1 /);
		expect(t('mc.ov.someWarn', { n: 1 })).not.toMatch(/cosa/);
	});

	it('detecta el idioma del navegador y cae al español', () => {
		expect(detectLocale(['en-US', 'es'])).toBe('en');
		expect(detectLocale(['fr-FR', 'es-CO'])).toBe('es');
		expect(detectLocale(['de'])).toBe('es');
		expect(detectLocale(undefined)).toBe('es');
	});

	it('las fechas relativas y los tamaños siguen el idioma', () => {
		const now = Date.UTC(2026, 11, 24, 12, 0, 0);
		setLocale('es');
		expect(relativeTime(now - 5 * 60_000, now)).toMatch(/hace 5 min/);
		expect(formatBytes(1536)).toBe('1,5 KB');
		setLocale('en');
		expect(relativeTime(now - 5 * 60_000, now)).toMatch(/5 min\.? ago/);
		expect(formatBytes(1536)).toBe('1.5 KB');
	});
});
