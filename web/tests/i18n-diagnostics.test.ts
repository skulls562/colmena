import { existsSync, readFileSync } from 'node:fs';
import { afterEach, describe, expect, it } from 'vitest';
import { setLocale, tCheck, tFinding, tFix, tIncident } from '../src/lib/i18n';
import { AUDIT_FINDINGS_EN, joinAndEn, KNOWN_ISSUES_EN } from '../src/lib/i18n/en.audit';
import { DOCTOR_FIXES_EN, DOCTOR_RULES_EN, FIX_WARNINGS_EN } from '../src/lib/i18n/en.doctor';
import { PREFLIGHT_CHECKS_EN } from '../src/lib/i18n/en.preflight';

afterEach(() => setLocale('es'));

const SPANISH = /\b(servidor(es)?|instancia(s)?|copia(s)? de seguridad|contraseña|jugador(es)?|cerrar|guardar|cancelar|eliminar|portería|mundo(s)?|compilación|puerto)\b|[áéíóúñ¿¡]/i;

describe('traducción del doctor de errores y sus arreglos', () => {
	it('en español devuelve el texto de la API sin tocarlo', () => {
		setLocale('es');
		const inc = {
			rule: 'java_version',
			title: 'Java demasiado antiguo: hace falta Java 25 y hay Java 21',
			detail: 'Lo que se está cargando (Main) necesita una versión de Java más nueva.',
			hint: 'Vuelve a instalarlo.',
			params: { need: '25', have: '21', class: 'Main' }
		};
		expect(tIncident(inc)).toEqual({ title: inc.title, detail: inc.detail, hint: inc.hint });

		const fx = {
			action: 'set_ram',
			code: 'ram_raise',
			title: 'Subir la memoria del juego a 3072 MB',
			detail: 'Es lo que cabe en este equipo sin ahogarlo.',
			params: { mb: '3072' }
		};
		expect(tFix(fx)).toEqual({ title: fx.title, detail: fx.detail });
	});

	it('en inglés traduce incidentes con variables y cae al respaldo de la API si faltan datos o la regla no existe', () => {
		setLocale('en');
		expect(
			tIncident({
				rule: 'java_version',
				title: 'ES',
				detail: 'ES',
				hint: 'ES',
				params: { need: '25', have: '21', class: 'net/minecraft/Main' }
			})
		).toEqual({
			title: 'Java is too old: Java 25 is required and Java 21 is installed',
			detail: 'What is being loaded (net/minecraft/Main) requires a newer Java version than the one the server is using.',
			hint: 'If this is the server itself, reinstall it: Colmena picks the Java version each release needs. If it is a plugin or mod, find a version compatible with your Java or remove it.'
		});

		expect(
			tIncident({
				rule: 'dependency',
				title: 'ES',
				detail: 'ES',
				hint: 'ES',
				params: { dep: 'Vault, WorldEdit', mod: 'Un plugin' }
			})
		).toMatchObject({
			title: 'Missing dependency: Vault, WorldEdit',
			detail: 'A plugin requires Vault, WorldEdit, which is not installed.'
		});

		expect(
			tIncident({
				rule: 'crashed',
				title: 'ES',
				detail: 'ES',
				params: { reason: 'sin motivo conocido' }
			})
		).toMatchObject({
			title: 'The server crashed',
			detail: 'It shut down unexpectedly. Colmena recorded: no known reason.'
		});

		// Regla desconocida o variable obligatoria ausente: respaldo de la API.
		expect(tIncident({ rule: 'nueva_regla', title: 'Título API', detail: 'Detalle API', hint: 'Pista API' })).toEqual({
			title: 'Título API',
			detail: 'Detalle API',
			hint: 'Pista API'
		});
		expect(tIncident({ rule: 'dependency', title: 'Falta X', detail: 'Necesita X' })).toMatchObject({
			title: 'Falta X',
			detail: 'Necesita X'
		});
	});

	it('en inglés traduce arreglos y avisos, y cae al respaldo de la API si falta el código', () => {
		setLocale('en');
		expect(
			tFix({
				action: 'set_ram',
				code: 'ram_raise',
				title: 'Subir la memoria del juego a 3072 MB',
				detail: 'Es lo que cabe.',
				params: { mb: '3072' }
			})
		).toEqual({
			title: 'Raise game memory to 3072 MB',
			detail: 'Fits on this machine without starving it.'
		});

		expect(
			tFix({
				action: 'set_port',
				code: 'port_free',
				title: 'Usar el puerto 25566',
				detail: 'Está libre.',
				params: { port: '25566' },
				warning: 'El servidor tiene online-mode=false: cualquiera puede entrar con ese nombre, también con el de un operador.'
			})
		).toEqual({
			title: 'Use port 25566',
			detail: 'It is free. Your friends will need to use it in the address.',
			warning: 'The server has online-mode=false: anyone can join under that name, including an operator’s.'
		});

		expect(tFix({ action: 'set_ram', title: 'Texto libre IA', detail: 'Motivo IA' })).toEqual({
			title: 'Texto libre IA',
			detail: 'Motivo IA'
		});
	});

	it('cubre todas las reglas de internal/mc/doctor/rules.go y sin palabras españolas evidentes', () => {
		setLocale('en');
		const file = new URL('../../internal/mc/doctor/rules.go', import.meta.url);
		if (existsSync(file)) {
			const src = readFileSync(file, 'utf8');
			const ids = new Set([...src.matchAll(/\bid:\s*"([a-z_]+)"/g)].map((m) => m[1]));
			for (const id of ids) {
				expect(DOCTOR_RULES_EN[id], `falta regla ${id}`).toBeDefined();
			}
		}

		const sample = {
			need: '21',
			have: '17',
			class: 'Main',
			what: 'Java heap space',
			dep: 'Fabric API',
			mod: 'Sodium',
			who: ': freecam',
			api: '1.21',
			file: 'Foo.jar',
			plugin: 'WorldGuard',
			reason: 'exit code 1',
			attempt: '1',
			max: '3',
			minutes: '30',
			description: 'Ticking entity',
			exception: 'NullPointerException'
		};
		for (const id of Object.keys(DOCTOR_RULES_EN)) {
			const out = tIncident({ rule: id, title: 'ES', detail: 'ES', hint: 'ES', params: sample });
			expect(out.title, `${id}.title`).not.toBe('ES');
			expect(out.detail, `${id}.detail`).not.toBe('ES');
			expect(out.hint, `${id}.hint`).not.toBe('ES');
			expect(SPANISH.test(`${out.title} ${out.detail} ${out.hint ?? ''}`), id).toBe(false);
		}

		const fixSample = { mb: '3072', port: '25566', n: '8' };
		for (const [code, spec] of Object.entries(DOCTOR_FIXES_EN)) {
			const out = tFix({ action: 'x', code, title: 'ES', detail: spec.detail ? 'ES' : undefined, params: fixSample });
			expect(out.title, `${code}.title`).not.toBe('ES');
			if (spec.detail) expect(out.detail, `${code}.detail`).not.toBe('ES');
			expect(SPANISH.test(`${out.title} ${out.detail ?? ''}`), code).toBe(false);
		}
		for (const [es, en] of Object.entries(FIX_WARNINGS_EN)) {
			expect(en.trim(), es).not.toBe('');
			expect(SPANISH.test(en), es).toBe(false);
		}
	});
});

describe('traducción de comprobaciones previas (inspect y preflight)', () => {
	it('en español devuelve el texto de la API y en inglés sustituye variables por code/id', () => {
		const check = {
			id: 'settings',
			code: 'settings.unread',
			title: 'Hay ajustes que ya no hacen nada',
			detail: 'Minecraft 1.21.11 no lee pvp, allow-nether y 2 más en server.properties.',
			fix: 'Quítalos para no confundirte.',
			params: { mc: '1.21.11', keys: 'pvp, allow-nether', more: '2' }
		};

		setLocale('es');
		expect(tCheck(check)).toEqual({ title: check.title, detail: check.detail, fix: check.fix });

		setLocale('en');
		expect(tCheck(check)).toEqual({
			title: 'Some settings no longer do anything',
			detail: 'Minecraft 1.21.11 does not read pvp, allow-nether and 2 more in server.properties. Some of them are now world rules (gamerule).',
			fix: 'Remove them to avoid confusion; the server works the same.'
		});

		expect(tCheck({ id: 'desconocido', code: 'desconocido', title: 'Título API', detail: 'Detalle API' })).toEqual({
			title: 'Título API',
			detail: 'Detalle API'
		});
	});

	it('todas las comprobaciones de preflight se traducen sin español residual', () => {
		setLocale('en');
		const sample = {
			installed: 'Paper 1.21.4',
			wanted: 'Paper 1.21.11',
			name: 'Paper 1.21.11',
			build: '278',
			error: 'network error',
			software: 'Paper',
			version: '26.4',
			major: '21',
			port: '25565',
			limit: '1500',
			min: '1024',
			ram: '2048',
			heap: '1536',
			suggest: '2560',
			need: '5120',
			total: '16000',
			free: '2000',
			gb: '3.2',
			world: 'world',
			world_version: '26.3',
			server_version: '1.21.11',
			mc: '1.21.11',
			keys: 'pvp',
			more: '1',
			address: 'friends.example.com',
			host: '127.0.0.1',
			where: '192.168.1.20:25565',
			who: 'gate'
		};

		for (const [code, spec] of Object.entries(PREFLIGHT_CHECKS_EN)) {
			const out = tCheck({ id: code.split('.')[0], code, title: 'ES', detail: 'ES', fix: spec.fix ? 'ES' : undefined, params: sample });
			expect(out.title, `${code}.title`).not.toBe('ES');
			expect(out.detail, `${code}.detail`).not.toBe('ES');
			if (spec.fix) expect(out.fix, `${code}.fix`).not.toBe('ES');
			expect(SPANISH.test(`${out.title} ${out.detail} ${out.fix ?? ''}`), code).toBe(false);
		}
	});
});

describe('traducción de la revisión de contenido (audit y known)', () => {
	it('en inglés traduce los hallazgos del servidor con params y deja intactos los de compat.ts sin params', () => {
		setLocale('en');
		expect(joinAndEn(['Paper', 'Spigot', 'Bukkit'])).toBe('Paper, Spigot and Bukkit');

		expect(
			tFinding({
				id: 'dep:fabric-api',
				code: 'missing_dependency',
				title: 'Falta «Fabric API»',
				detail: 'Lo necesita «Lithium» y «Sodium».',
				fix: 'Búscalo en la tienda e instálalo.',
				params: { name: 'Fabric API', by: 'Lithium\nSodium' }
			})
		).toEqual({
			title: 'Missing “Fabric API”',
			detail: 'Required by “Lithium” and “Sodium”.',
			fix: 'Search for it in the store and install it.'
		});

		expect(
			tFinding({
				id: 'known:spark-bundled',
				code: 'known_issue',
				title: '«spark» ya viene dentro del servidor',
				detail: 'ES',
				fix: 'ES',
				params: { issue: 'spark-bundled', name: 'spark' }
			})
		).toEqual({
			title: '“spark” is already bundled with the server',
			detail: 'Since Minecraft 1.21, Paper and its forks include spark and do not load the plugin.',
			fix: 'Remove it: the spark command still works the same.'
		});

		// Sin `params` (hallazgo ya traducido en cliente por `compat.ts`): no se pisa.
		const clientFinding = {
			id: 'dup:a',
			code: 'duplicate',
			title: '“WorldEdit” appears twice',
			detail: 'Keeping two copies usually causes errors.'
		};
		expect(tFinding(clientFinding)).toEqual({ title: clientFinding.title, detail: clientFinding.detail });
	});

	it('cubre todos los códigos de auditoría y todos los problemas conocidos de known.yaml sin español residual', () => {
		setLocale('en');
		const knownFile = new URL('../../internal/mc/content/known.yaml', import.meta.url);
		if (existsSync(knownFile)) {
			const src = readFileSync(knownFile, 'utf8');
			const ids = [...src.matchAll(/^\s*-\s*id:\s*([a-z0-9-]+)\s*$/gm)].map((m) => m[1]);
			expect(ids.length).toBeGreaterThan(0);
			for (const id of ids) {
				expect(KNOWN_ISSUES_EN[id], `falta known.yaml ${id}`).toBeDefined();
			}
		}

		const sample = {
			name: 'Sodium',
			target: 'Paper 1.21.4',
			loaders: 'fabric\nquilt',
			source: 'store',
			kind: 'api',
			need: '1.22',
			have: '1.21.4',
			versions: '1.20.4\n1.20.6',
			count: '2',
			by: 'Lithium\nIris',
			other: 'OptiFine',
			what: 'mods',
			dir: 'plugins',
			page: 'https://example.com',
			current: '1.0',
			latest: '2.0',
			stale: 'true'
		};

		for (const code of Object.keys(AUDIT_FINDINGS_EN)) {
			const out = tFinding({ id: `${code}:x`, code, title: 'ES', detail: 'ES', fix: 'ES', params: sample });
			expect(out.title, `${code}.title`).not.toBe('ES');
			expect(out.detail, `${code}.detail`).not.toBe('ES');
			expect(out.fix, `${code}.fix`).not.toBe('ES');
			expect(SPANISH.test(`${out.title} ${out.detail} ${out.fix ?? ''}`), code).toBe(false);
		}
		// Segunda variante de wrong_version (`listed`) y client_only (`file`).
		const listed = tFinding({
			id: 'version:x',
			code: 'wrong_version',
			title: 'ES',
			detail: 'ES',
			fix: 'ES',
			params: { ...sample, kind: 'listed', truncated: 'true' }
		});
		expect(listed.detail).toContain('…, 1.20.4 and 1.20.6');
		expect(SPANISH.test(`${listed.title} ${listed.detail} ${listed.fix ?? ''}`)).toBe(false);

		const fileClient = tFinding({
			id: 'client:x',
			code: 'client_only',
			title: 'ES',
			detail: 'ES',
			fix: 'ES',
			params: { name: 'Sodium', source: 'file' }
		});
		expect(fileClient.detail).toContain('Its own file');

		for (const issue of Object.keys(KNOWN_ISSUES_EN)) {
			const out = tFinding({ id: `known:${issue}`, code: 'known_issue', title: 'ES', detail: 'ES', fix: 'ES', params: { issue, name: 'TestMod' } });
			expect(out.title, `${issue}.title`).not.toBe('ES');
			expect(out.detail, `${issue}.detail`).not.toBe('ES');
			expect(out.fix, `${issue}.fix`).not.toBe('ES');
			expect(SPANISH.test(`${out.title} ${out.detail} ${out.fix ?? ''}`), issue).toBe(false);
		}
	});
});
