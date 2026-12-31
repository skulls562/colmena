import { t } from '../i18n';
import type { CreateInstanceBody } from '../types';
import { MC_TEMPLATE, type McCreateKind, type McSoftware, type McVersion, type ModpackInstallBody } from './types';

export type CreateStep = 'kind' | 'software' | 'resources' | 'eula' | 'network' | 'review';
export const CREATE_STEPS: readonly CreateStep[] = ['kind', 'software', 'resources', 'eula', 'network', 'review'];

export type NetworkMode = 'home' | 'tunnel' | 'lan';
/** Quién puede entrar: cualquiera con la dirección, solo los de la lista blanca, o con aprobación de cada entrada (portería, llega con el túnel). */
export type AccessMode = 'open' | 'whitelist' | 'gate';
export type JvmProfile = 'recommended' | 'advanced';

export interface CreateDraft {
	kind: McCreateKind | null;
	software: string;
	version: string;
	/** Solo para modpacks: el paquete elegido (su loader y versión salen de él). */
	modpack: string;
	name: string;
	ram_mb: number;
	port: number;
	motd: string;
	max_players: number;
	difficulty: 'peaceful' | 'easy' | 'normal' | 'hard';
	gamemode: 'survival' | 'creative' | 'adventure';
	online_mode: boolean;
	jvm_profile: JvmProfile;
	eula: boolean;
	network: NetworkMode;
	access: AccessMode;
	/** Carpeta propia; vacía, la de los servidores. */
	dir: string;
}

export const MIN_RAM_MB = 1024;
export const MAX_RAM_MB = 32768;
export const MIN_PORT = 1024;
export const MAX_PORT = 65535;
export const DEFAULT_PORT = 25565;
export const EULA_URL = 'https://www.minecraft.net/eula';

export function emptyDraft(): CreateDraft {
	return {
		kind: null,
		software: '',
		version: '',
		modpack: '',
		name: '',
		ram_mb: 4096,
		port: DEFAULT_PORT,
		motd: t('mc.cr.defaultMotd'),
		max_players: 20,
		difficulty: 'normal',
		gamemode: 'survival',
		online_mode: true,
		jvm_profile: 'recommended',
		eula: false,
		network: 'lan',
		access: recommendedAccess('lan'),
		dir: ''
	};
}

/**
 * Lo que conviene por defecto: un servidor solo para tu red no necesita lista (cualquiera con la dirección, con cuentas oficiales);
 * en cuanto se abre a internet, lista blanca. Desde Minecraft 26.3 la lista viene encendida y, vacía, no deja entrar a nadie.
 */
export const recommendedAccess = (network: NetworkMode): AccessMode => (network === 'lan' ? 'open' : 'whitelist');

/** Lo que la persona eligió como ajuste de `server.properties`. La plantilla de M1 no tiene variable para la lista blanca: se aplica al terminar la instalación (PUT …/properties). */
export const accessProperties = (d: Pick<CreateDraft, 'access'>): Record<string, string> => ({ 'white-list': d.access === 'whitelist' ? 'true' : 'false' });

/** RAM recomendada: los mods y modpacks piden bastante más que el vanilla; cada 10 jugadores suman medio giga. */
export function recommendedRam(kind: McCreateKind | null, maxPlayers: number): number {
	const base = kind === 'modpack' ? 6144 : kind === 'mods' ? 4096 : kind === 'plugins' ? 3072 : 2048;
	const extra = Math.max(0, Math.ceil((maxPlayers - 10) / 10)) * 512;
	return Math.min(MAX_RAM_MB, base + extra);
}

/** La recomendada, sin superar lo que el servidor dice que cabe en este equipo (`fits`). */
export function fitRam(kind: McCreateKind | null, maxPlayers: number, fits?: number): number {
	const want = recommendedRam(kind, maxPlayers);
	return fits && fits > 0 ? Math.min(want, fits) : want;
}

/**
 * Distancia de vista y de simulación con la que nacer, o `null` para dejar la estándar de Minecraft (10).
 * Solo baja si la memoria elegida no llega a la recomendada: 8, o 6 si no llega ni a dos tercios.
 */
export function lowDistance(d: Pick<CreateDraft, 'kind' | 'max_players' | 'ram_mb'>): 8 | 6 | null {
	if (!d.kind) return null;
	const want = recommendedRam(d.kind, d.max_players);
	if (d.ram_mb >= want) return null;
	return d.ram_mb * 3 >= want * 2 ? 8 : 6;
}

export const softwareForKind = (list: readonly McSoftware[], kind: McCreateKind | null): McSoftware[] => (kind === 'vanilla' || kind === 'plugins' || kind === 'mods' ? list.filter((s) => s.kind === kind) : []);

/** Lista buscable. Las versiones sin estable salen igual (apagadas y con su motivo): quien las busca sabe por qué no puede elegirlas. Conserva el orden del servidor. */
export function filterVersions(list: readonly McVersion[], query: string): McVersion[] {
	const q = query.trim().toLowerCase();
	return list.filter((v) => !q || v.id.toLowerCase().includes(q));
}
export const latestStable = (list: readonly McVersion[]): McVersion | undefined => list.find((v) => v.stable);

export type CreateErrorCode =
	| 'kind.required'
	| 'software.required'
	| 'version.required'
	| 'version.unknown'
	| 'version.unstable'
	| 'modpack.required'
	| 'name.empty'
	| 'name.long'
	| 'ram.range'
	| 'port.range'
	| 'port.taken'
	| 'players.range'
	| 'motd.long'
	| 'eula.required';
export type CreateErrors = Partial<Record<'kind' | 'software' | 'version' | 'modpack' | 'name' | 'ram_mb' | 'port' | 'max_players' | 'motd' | 'eula', CreateErrorCode>>;

export interface CreateContext {
	usedPorts: ReadonlySet<number>;
	versions: readonly McVersion[];
}

/** Errores del paso indicado. Un paso sin errores deja avanzar; la revisión final vuelve a comprobar todos. */
export function validateStep(step: CreateStep, d: CreateDraft, ctx: CreateContext): CreateErrors {
	const e: CreateErrors = {};
	if (step === 'kind') {
		if (!d.kind) e.kind = 'kind.required';
	} else if (step === 'software') {
		if (d.kind === 'modpack') {
			if (!d.modpack) e.modpack = 'modpack.required';
		} else {
			if (!d.software) e.software = 'software.required';
			if (!d.version) e.version = 'version.required';
			else if (ctx.versions.length && !ctx.versions.some((v) => v.id === d.version)) e.version = 'version.unknown';
			else if (ctx.versions.some((v) => v.id === d.version && !v.stable)) e.version = 'version.unstable';
		}
	} else if (step === 'resources') {
		const name = d.name.trim();
		if (!name) e.name = 'name.empty';
		else if (name.length > 60) e.name = 'name.long';
		if (!Number.isInteger(d.ram_mb) || d.ram_mb < MIN_RAM_MB || d.ram_mb > MAX_RAM_MB) e.ram_mb = 'ram.range';
		if (!Number.isInteger(d.port) || d.port < MIN_PORT || d.port > MAX_PORT) e.port = 'port.range';
		else if (ctx.usedPorts.has(d.port)) e.port = 'port.taken';
		if (!Number.isInteger(d.max_players) || d.max_players < 1 || d.max_players > 500) e.max_players = 'players.range';
		if (d.motd.length > 59) e.motd = 'motd.long';
	} else if (step === 'eula') {
		if (!d.eula) e.eula = 'eula.required';
	}
	return e;
}

export function validateAll(d: CreateDraft, ctx: CreateContext): CreateErrors {
	return CREATE_STEPS.reduce<CreateErrors>((acc, s) => ({ ...acc, ...validateStep(s, d, ctx) }), {});
}
export const hasErrors = (e: CreateErrors) => Object.keys(e).length > 0;

/** Primer paso con errores (para volver a él desde la revisión), o null. */
export function firstInvalidStep(d: CreateDraft, ctx: CreateContext): CreateStep | null {
	return CREATE_STEPS.find((s) => hasErrors(validateStep(s, d, ctx))) ?? null;
}

/**
 * Cuerpo de `POST /api/instances`. `eula_accepted` solo sale a `true` si la persona lo marcó.
 * La red (casa, túnel, solo LAN) y quién puede entrar no viajan aquí: la plantilla de M1 no tiene esas variables. La red se guardará
 * con el acceso (M6) y la lista blanca se aplica con `accessProperties` cuando termina la instalación.
 * `limits.ram_mb` va a 0 a propósito: la memoria del juego es `variables.ram_mb`; con un límite igual, el juego recibiría solo un 80 %.
 */
export function buildCreateBody(d: CreateDraft): CreateInstanceBody {
	const distance = lowDistance(d);
	return {
		name: d.name.trim(),
		template: MC_TEMPLATE,
		variables: {
			software: d.kind === 'modpack' ? 'modpack' : d.software,
			mc_version: d.kind === 'modpack' ? '' : d.version,
			...(d.kind === 'modpack' ? { modpack: d.modpack } : {}),
			eula_accepted: d.eula === true,
			motd: d.motd,
			max_players: d.max_players,
			difficulty: d.difficulty,
			gamemode: d.gamemode,
			online_mode: d.online_mode,
			// Se escribe ya al instalar, aunque se cierre la página. Con portería no se toca: la apaga al ponerse.
			...(d.access === 'gate' ? {} : { whitelist: d.access === 'whitelist' }),
			ram_mb: d.ram_mb,
			...(distance ? { view_distance: distance, simulation_distance: distance } : {}),
			jvm_profile: d.jvm_profile
		},
		ports: { game: d.port },
		limits: { ram_mb: 0 },
		restart: { enabled: true, max_attempts: 3, delay_s: 10 },
		tags: d.kind ? [d.kind] : [],
		...(d.dir.trim() ? { dir: d.dir.trim() } : {})
	};
}

/**
 * Cuerpo de `POST /api/minecraft/modpacks/install`: el paquete (por su `token` de la vista previa) pone el software, la versión y el cargador;
 * `confirm` es el sello de esa vista previa (el servidor comprueba que el pack sigue siendo el mismo); lo demás es como en `buildCreateBody`. Ningún guion del paquete se conserva: `keep_scripts` va vacío a propósito.
 */
export function buildModpackBody(d: CreateDraft, token: string, confirm?: string): ModpackInstallBody {
	const b = buildCreateBody(d);
	const { software: _software, mc_version: _version, modpack: _modpack, ...variables } = b.variables ?? {};
	return { token, name: b.name, variables, ports: b.ports, limits: { ram_mb: 0 }, restart: b.restart, tags: ['modpack'], keep_scripts: [], ...(b.dir ? { dir: b.dir } : {}), ...(confirm ? { confirm } : {}) };
}

/**
 * El puerto que propone el servidor (que sí ve lo que usan otros programas). Si no contesta o lo que dice no
 * sirve, el libre según las instancias de Colmena.
 */
export async function freePort(ask: () => Promise<number>, used: ReadonlySet<number>): Promise<number> {
	const port = await ask().catch(() => 0);
	return Number.isInteger(port) && port >= MIN_PORT && port <= MAX_PORT && !used.has(port) ? port : suggestPort(used);
}

/** Puerto libre más cercano a partir del habitual. */
export function suggestPort(used: ReadonlySet<number>, from = DEFAULT_PORT): number {
	let p = from;
	while (used.has(p) && p < MAX_PORT) p++;
	return p;
}
