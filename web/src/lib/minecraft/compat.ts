import type { AuditFinding, ContentDependency, ContentHit, ContentItem, ContentKind, McSoftwareKind } from './types';

/** Qué «loader» de una tienda sirve para cada software del servidor (el primero es el propio). */
const ACCEPTED: Record<string, string[]> = {
	paper: ['paper', 'spigot', 'bukkit'],
	purpur: ['purpur', 'paper', 'spigot', 'bukkit'],
	folia: ['folia'],
	spigot: ['spigot', 'bukkit'],
	fabric: ['fabric'],
	quilt: ['quilt', 'fabric'],
	forge: ['forge'],
	neoforge: ['neoforge']
};

export const PLUGIN_SOFTWARE = ['paper', 'purpur', 'folia', 'spigot'];

export function acceptedLoaders(software: string): string[] {
	return ACCEPTED[software] ?? [];
}

/** `plugin` para los servidores de plugins y `mod` para los de mods; el vanilla no admite ninguno. */
export function contentKindFor(kind: McSoftwareKind): ContentKind | null {
	return kind === 'plugins' ? 'plugin' : kind === 'mods' ? 'mod' : null;
}

export interface CompatContext {
	software: string;
	mc_version: string;
	kind: ContentKind;
}
export type CompatReason = 'kind' | 'loader' | 'version' | 'server_side';
export interface Compat {
	ok: boolean;
	reason?: CompatReason;
}

/** `1.21` encaja con `1.21.4`: las tiendas publican a veces solo la serie. */
export function versionMatches(wanted: string, published: string): boolean {
	return wanted === published || wanted.startsWith(`${published}.`);
}

export function compatibility(h: Pick<ContentHit, 'kind' | 'loaders' | 'mc_versions' | 'side'>, c: CompatContext): Compat {
	if (h.kind !== c.kind) return { ok: false, reason: 'kind' };
	if (h.side.server === 'unsupported') return { ok: false, reason: 'server_side' };
	const accepted = acceptedLoaders(c.software);
	if (!h.loaders.some((l) => accepted.includes(l))) return { ok: false, reason: 'loader' };
	if (!h.mc_versions.some((v) => versionMatches(c.mc_version, v))) return { ok: false, reason: 'version' };
	return { ok: true };
}

export function filterHits(hits: readonly ContentHit[], c: CompatContext, onlyCompatible: boolean): ContentHit[] {
	return onlyCompatible ? hits.filter((h) => compatibility(h, c).ok) : [...hits];
}

/** Loader que se manda a la búsqueda: el del propio software, para que la tienda ya filtre. */
export function searchLoader(software: string): string | undefined {
	return ACCEPTED[software]?.[0];
}

/* ---------- Auditoría de lo instalado ---------- */
const slug = (s: string) => s.toLowerCase().replace(/[^a-z0-9]+/g, '');

/** Duplicados, solo-cliente, dependencias que faltan y versión o loader equivocados. Pura: sirve igual con datos del servidor. */
export function auditContent(items: readonly ContentItem[], c: { software: string; mc_version: string }): AuditFinding[] {
	const out: AuditFinding[] = [];
	const accepted = acceptedLoaders(c.software);

	const byName = new Map<string, ContentItem[]>();
	for (const i of items) byName.set(slug(i.name), [...(byName.get(slug(i.name)) ?? []), i]);
	for (const [, group] of byName) {
		if (group.length > 1) {
			out.push({ id: `dup:${group[0].id}`, severity: 'warn', code: 'duplicate', title: `«${group[0].name}» está instalado dos veces`, detail: 'Dos archivos del mismo mod o plugin suelen provocar errores al arrancar. Deja el más nuevo.', items: group.map((g) => g.file) });
		}
	}
	for (const i of items) {
		if (i.kind === 'mod' && i.side.server === 'unsupported') {
			out.push({ id: `client:${i.id}`, severity: 'bad', code: 'client_only', title: `«${i.name}» es solo para el cliente`, detail: 'Este mod no funciona en un servidor y puede impedir que arranque. Quítalo; tus jugadores lo instalan en su juego.', items: [i.file] });
		}
		if (!i.loaders.some((l) => accepted.includes(l))) {
			out.push({ id: `loader:${i.id}`, severity: 'bad', code: 'wrong_loader', title: `«${i.name}» no es para ${c.software}`, detail: `Está hecho para ${i.loaders.join(', ') || 'otro software'}. Busca la versión de ${c.software}.`, items: [i.file] });
		} else if (!i.mc_versions.some((v) => versionMatches(c.mc_version, v))) {
			out.push({ id: `ver:${i.id}`, severity: 'warn', code: 'wrong_version', title: `«${i.name}» no declara la versión ${c.mc_version}`, detail: `Su archivo es para ${i.mc_versions.join(', ') || 'otras versiones'}. Puede funcionar, pero es la primera sospecha si algo falla.`, items: [i.file] });
		}
	}
	const have = new Set(items.flatMap((i) => [i.id, slug(i.name)]));
	const missing = new Map<string, { dep: ContentDependency; by: string[] }>();
	for (const i of items) {
		for (const d of i.dependencies) {
			if (d.kind !== 'required' || have.has(d.id) || have.has(slug(d.name))) continue;
			const m = missing.get(d.id) ?? { dep: d, by: [] };
			m.by.push(i.name);
			missing.set(d.id, m);
		}
	}
	for (const [id, m] of missing) {
		out.push({ id: `dep:${id}`, severity: 'bad', code: 'missing_dependency', title: `Falta «${m.dep.name}»`, detail: `Lo necesita ${m.by.join(', ')}. Instálalo desde la tienda.`, items: m.by });
	}
	return out.sort((a, b) => (a.severity === b.severity ? 0 : a.severity === 'bad' ? -1 : 1));
}
