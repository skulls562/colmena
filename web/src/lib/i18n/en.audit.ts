// Traducciones al inglés de la revisión de plugins y mods que Go genera en español:
// - `internal/mc/content/audit.go` (por Finding.Code + Finding.Params)
// - `internal/mc/content/known.go` y `known.yaml` (known_issue por issue id y outdated)

import type { DiagnosticTextFn } from './en.doctor';

export interface AuditFindingText {
	title: DiagnosticTextFn;
	detail: DiagnosticTextFn;
	fix?: DiagnosticTextFn;
}

export function joinAndEn(list: readonly string[]): string {
	if (list.length === 0) return '';
	if (list.length === 1) return list[0];
	return `${list.slice(0, -1).join(', ')} and ${list[list.length - 1]}`;
}

const splitList = (raw: string | undefined): string[] => (raw ? raw.split('\n').filter(Boolean) : []);

export const AUDIT_FINDINGS_EN: Record<string, AuditFindingText> = {
	changed_file: {
		title: (p) => (p.name ? `“${p.name}” changed since it was installed` : undefined),
		detail: 'The file no longer matches what Colmena downloaded. Some plugins update themselves; if you did not expect this, treat it with caution.',
		fix: 'Remove it and install it again from the store.'
	},
	missing_file: {
		title: (p) => (p.name ? `Missing file for “${p.name}”` : undefined),
		detail: 'It is recorded as installed, but someone deleted or moved its jar.',
		fix: 'Remove it from the list and install it again if you want it.'
	},
	not_recognized: {
		title: (p) => (p.name ? `“${p.name}” does not look like a plugin or mod` : undefined),
		detail: 'The file is corrupted or is for something else: the server will ignore it or throw an error.',
		fix: 'Remove it and download it again from its official page.'
	},
	wrong_loader: {
		title: (p) => (p.name && p.target ? `“${p.name}” is not for ${p.target}` : undefined),
		detail: (p) => {
			const loaders = splitList(p.loaders);
			return loaders.length ? `It is built for ${joinAndEn(loaders)}.` : undefined;
		},
		fix: 'Remove it and look for the version for your server in the store.'
	},
	client_only: {
		title: (p) => (p.name ? `“${p.name}” is client-only` : undefined),
		detail: (p) =>
			p.source === 'file'
				? 'Its own file says it is not used on servers: it does nothing here.'
				: p.source === 'store'
					? 'Its store says it does not work on servers and may prevent startup.'
					: undefined,
		fix: 'Remove it; your players install it in their own game.'
	},
	wrong_version: {
		title: (p) => {
			if (!p.name) return undefined;
			if (p.kind === 'api') return `“${p.name}” requires a newer Minecraft version`;
			if (p.kind === 'listed' && p.have) return `“${p.name}” does not list support for ${p.have}`;
			return undefined;
		},
		detail: (p) => {
			if (p.kind === 'api' && p.need && p.have) {
				return `It requires version ${p.need} or newer and this server is ${p.have}: it will not load.`;
			}
			if (p.kind === 'listed') {
				const versions = splitList(p.versions);
				if (!versions.length) return undefined;
				const list = p.truncated === 'true' ? `…, ${joinAndEn(versions)}` : joinAndEn(versions);
				return `Published for ${list}. It may work, but it is the first suspect if something fails.`;
			}
			return undefined;
		},
		fix: (p) =>
			p.kind === 'api'
				? 'Install an older version of the plugin or update the server.'
				: p.kind === 'listed'
					? 'Update it from the store.'
					: undefined
	},
	duplicate: {
		title: (p) => {
			if (!p.name || !p.count) return undefined;
			return p.count === '2' ? `“${p.name}” is installed twice` : `“${p.name}” is installed multiple times`;
		},
		detail: 'Two files of the same plugin or mod usually prevent the server from starting.',
		fix: 'Keep only the newest one and remove the rest.'
	},
	missing_dependency: {
		title: (p) => (p.name ? `Missing “${p.name}”` : undefined),
		detail: (p) => {
			const by = splitList(p.by).map((n) => `“${n}”`);
			return by.length ? `Required by ${joinAndEn(by)}.` : undefined;
		},
		fix: 'Search for it in the store and install it.'
	},
	incompatible: {
		title: (p) => (p.name && p.other ? `“${p.name}” does not work alongside “${p.other}”` : undefined),
		detail: (p) => (p.name ? `Reported by the author of “${p.name}”.` : undefined),
		fix: 'Remove one of the two.'
	},
	wrong_folder: {
		title: (p) => (p.other ? `Unused files in “${p.other}”` : undefined),
		detail: (p) => (p.target && p.what && p.dir ? `${p.target} does not load ${p.what}: it only looks in the “${p.dir}” folder.` : undefined),
		fix: 'Look for an equivalent in the store or create another server for them.'
	},
	manual_download: {
		title: (p) => (p.name ? `Missing “${p.name}” from the modpack` : undefined),
		detail: 'Its author does not allow automated downloads.',
		fix: (p) => (p.page ? `Download it from ${p.page} and upload it here.` : 'Download it from its official page and upload it here.')
	},
	outdated: {
		title: (p) => (p.name ? `“${p.name}” has a new version` : undefined),
		detail: (p) => {
			if (!p.current || !p.latest) return undefined;
			const base = `You have ${p.current} and ${p.latest} is available.`;
			return p.stale === 'true' ? `${base} Yours is more than six months behind.` : base;
		},
		fix: 'Update it: Colmena takes a backup first.'
	}
};

export const KNOWN_ISSUES_EN: Record<string, AuditFindingText> = {
	'spark-bundled': {
		title: (p) => (p.name ? `“${p.name}” is already bundled with the server` : undefined),
		detail: 'Since Minecraft 1.21, Paper and its forks include spark and do not load the plugin.',
		fix: 'Remove it: the spark command still works the same.'
	},
	'fawe-and-worldedit': {
		title: 'WorldEdit and FastAsyncWorldEdit do not work together',
		detail: 'FastAsyncWorldEdit is already a full WorldEdit replacement: with both installed, one will not load.',
		fix: 'Remove WorldEdit and keep FastAsyncWorldEdit.'
	},
	permissionsex: {
		title: 'PermissionsEx is abandoned',
		detail: 'It has not been updated in years and fails on modern Minecraft versions.',
		fix: 'Switch to LuckPerms, which can import its groups.'
	},
	'two-permission-plugins': {
		title: 'There are two permission plugins',
		detail: (p) => (p.name ? `“${p.name}” and LuckPerms do the same thing: permissions will depend on which one loads last.` : undefined),
		fix: 'Keep only one. LuckPerms can import data from the others.'
	},
	'plugin-reloaders': {
		title: (p) => (p.name ? `“${p.name}” hot-reloads plugins` : undefined),
		detail: 'Reloading a plugin while the server is running leaves leftovers from the old one, causing memory leaks and hard-to-trace bugs.',
		fix: 'Use it only for testing and restart the server after each change.'
	},
	lazydfu: {
		title: (p) => (p.name ? `“${p.name}” is no longer needed` : undefined),
		detail: 'Since Minecraft 1.19.4, the game itself does the same thing.',
		fix: 'Remove it.'
	},
	phosphor: {
		title: (p) => (p.name ? `“${p.name}” is abandoned` : undefined),
		detail: 'Minecraft rewrote its lighting engine in 1.20 and this mod was archived before that.',
		fix: 'Remove it; if lighting causes lag, try ScalableLux.'
	},
	'two-light-engines': {
		title: 'There are two lighting engine mods',
		detail: (p) => (p.name ? `“${p.name}” and Starlight or ScalableLux replace the same engine: together they prevent startup.` : undefined),
		fix: 'Remove Phosphor.'
	},
	'lithium-forks': {
		title: (p) => (p.name ? `“${p.name}” and Lithium are the same mod` : undefined),
		detail: (p) => (p.name ? `“${p.name}” is a port of Lithium for other loaders: both modify the same parts of the game and conflict.` : undefined),
		fix: 'Keep only Lithium if a version is available for your loader.'
	},
	'moonrise-and-c2me': {
		title: 'Moonrise and C2ME do not work together',
		detail: 'Both replace world chunk loading.',
		fix: 'Remove one of the two.'
	},
	optifine: {
		title: (p) => (p.name ? `“${p.name}” is client-only` : undefined),
		detail: 'It changes game graphics, which do not exist on a server, and can prevent startup.',
		fix: 'Remove it; your players install it in their own game.'
	}
};
