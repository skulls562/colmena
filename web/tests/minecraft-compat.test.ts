import { describe, expect, it } from 'vitest';
import { acceptedLoaders, auditContent, compatibility, contentKindFor, filterHits, searchLoader, versionMatches } from '../src/lib/minecraft/compat';
import type { ContentHit, ContentItem } from '../src/lib/minecraft/types';

const hit = (o: Partial<ContentHit> = {}): ContentHit => ({
	id: 'a', source: 'modrinth', name: 'EssentialsX', summary: '', author: '', downloads: 1, kind: 'plugin', loaders: ['paper', 'spigot'], mc_versions: ['1.21.4', '1.21.3'],
	side: { client: 'unsupported', server: 'required' }, latest: { version: '2.21', dependencies: [] }, ...o
});
const paper = { software: 'paper', mc_version: '1.21.4', kind: 'plugin' as const };
const item = (o: Partial<ContentItem> = {}): ContentItem => ({
	id: 'x', source: 'modrinth', name: 'Sodium', kind: 'mod', version: '1', file: 'sodium.jar', loaders: ['fabric'], mc_versions: ['1.21.4'],
	side: { client: 'required', server: 'optional' }, dependencies: [], installed_at: '2026-12-01T00:00:00Z', ...o
});

describe('compatibilidad', () => {
	it('un plugin de spigot sirve en paper, no en fabric', () => {
		expect(compatibility(hit(), paper).ok).toBe(true);
		expect(compatibility(hit(), { software: 'fabric', mc_version: '1.21.4', kind: 'mod' })).toEqual({ ok: false, reason: 'kind' });
	});
	it('distingue el motivo', () => {
		expect(compatibility(hit({ loaders: ['fabric'] }), paper).reason).toBe('loader');
		expect(compatibility(hit({ mc_versions: ['1.20.6'] }), paper).reason).toBe('version');
		expect(compatibility(hit({ side: { client: 'required', server: 'unsupported' } }), paper).reason).toBe('server_side');
		expect(compatibility(hit({ kind: 'mod' }), paper).reason).toBe('kind');
	});
	it('la serie 1.21 vale para 1.21.4', () => {
		expect(versionMatches('1.21.4', '1.21')).toBe(true);
		expect(versionMatches('1.21.4', '1.2')).toBe(false);
		expect(versionMatches('1.21', '1.21.4')).toBe(false);
	});
	it('purpur acepta lo de paper; quilt lo de fabric', () => {
		expect(acceptedLoaders('purpur')).toContain('paper');
		expect(acceptedLoaders('quilt')).toContain('fabric');
		expect(acceptedLoaders('desconocido')).toEqual([]);
		expect(searchLoader('quilt')).toBe('quilt');
	});
	it('filtra solo si se pide', () => {
		const hits = [hit(), hit({ id: 'b', loaders: ['forge'] })];
		expect(filterHits(hits, paper, true).map((h) => h.id)).toEqual(['a']);
		expect(filterHits(hits, paper, false)).toHaveLength(2);
	});
	it('tipo de contenido según el software', () => {
		expect(contentKindFor('plugins')).toBe('plugin');
		expect(contentKindFor('mods')).toBe('mod');
		expect(contentKindFor('vanilla')).toBeNull();
	});
});

describe('auditoría', () => {
	const ctx = { software: 'fabric', mc_version: '1.21.4' };
	it('lo sano no da hallazgos', () => {
		expect(auditContent([item({ side: { client: 'optional', server: 'required' } })], ctx)).toEqual([]);
	});
	it('detecta solo-cliente, duplicados, loader y versión', () => {
		const out = auditContent(
			[
				item({ id: '1', side: { client: 'required', server: 'unsupported' } }),
				item({ id: '2', name: 'Lithium', file: 'lithium-a.jar', side: { client: 'optional', server: 'required' } }),
				item({ id: '3', name: 'Lithium', file: 'lithium-b.jar', side: { client: 'optional', server: 'required' } }),
				item({ id: '4', name: 'Paper only', loaders: ['paper'], side: { client: 'unsupported', server: 'required' } }),
				item({ id: '5', name: 'Viejo', mc_versions: ['1.19'], side: { client: 'optional', server: 'required' } })
			],
			ctx
		);
		expect(out.map((f) => f.code).sort()).toEqual(['client_only', 'duplicate', 'wrong_loader', 'wrong_version']);
		expect(out[0].severity).toBe('bad');
	});
	it('dependencia obligatoria que falta, una vez por dependencia', () => {
		const dep = { id: 'fabric-api', name: 'Fabric API', kind: 'required' as const };
		const side = { client: 'optional' as const, server: 'required' as const };
		const out = auditContent([item({ id: '1', name: 'A', dependencies: [dep], side }), item({ id: '2', name: 'B', dependencies: [dep], side })], ctx);
		const missing = out.filter((f) => f.code === 'missing_dependency');
		expect(missing).toHaveLength(1);
		expect(missing[0].items).toEqual(['A', 'B']);
	});
	it('la dependencia instalada (por id o nombre) no falta; las opcionales no cuentan', () => {
		const side = { client: 'optional' as const, server: 'required' as const };
		const items = [
			item({ id: '1', name: 'A', side, dependencies: [{ id: 'fabric-api', name: 'Fabric API', kind: 'required' }, { id: 'o', name: 'Opt', kind: 'optional' }] }),
			item({ id: '2', name: 'Fabric API', side })
		];
		expect(auditContent(items, ctx)).toEqual([]);
	});
});
