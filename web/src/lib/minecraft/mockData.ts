/** Datos de ejemplo de la maqueta de Minecraft (VITE_MOCK=1). Inventados; no entran en la compilación normal. */
/* eslint-disable @typescript-eslint/no-explicit-any */
import type { ContentHit, ContentSource, McSoftware, McVersion, ModpackHit, ModpackMod } from './types';

export const SOFTWARE: McSoftware[] = [
	{ id: 'vanilla', kind: 'vanilla', name: 'Vanilla', description: 'El servidor oficial de Mojang, sin cambios. Ideal para una experiencia pura.', experimental: false },
	{ id: 'paper', kind: 'plugins', name: 'Paper', description: 'Rápido y estable, con soporte de plugins. La opción habitual para jugar con amigos.', loader: 'paper', experimental: false },
	{ id: 'purpur', kind: 'plugins', name: 'Purpur', description: 'Paper con muchos ajustes extra de jugabilidad.', loader: 'paper', experimental: false },
	{ id: 'folia', kind: 'plugins', name: 'Folia', description: 'Paper para servidores enormes: reparte el mundo entre varios hilos. Muchos plugins no lo soportan.', loader: 'folia', experimental: true },
	{ id: 'fabric', kind: 'mods', name: 'Fabric', description: 'Ligero y rápido en actualizarse; muchos mods de rendimiento.', loader: 'fabric', experimental: false },
	{ id: 'quilt', kind: 'mods', name: 'Quilt', description: 'Basado en Fabric y compatible con la mayoría de sus mods.', loader: 'quilt', experimental: false },
	{ id: 'neoforge', kind: 'mods', name: 'NeoForge', description: 'Para los mods grandes (tecnología, magia, dimensiones nuevas).', loader: 'neoforge', experimental: false },
	{ id: 'forge', kind: 'mods', name: 'Forge', description: 'El clásico de los mods; el más antiguo y con más historia.', loader: 'forge', experimental: false }
];

const v = (id: string, stable: boolean, java_major: number, released_at: string): McVersion => ({ id, stable, java_major, released_at });
const ALL: McVersion[] = [
	v('26.4.1', false, 25, '2026-12-10'),
	v('26.3', true, 25, '2026-09-15'),
	v('1.21.5-rc1', false, 21, '2026-12-18'),
	v('1.21.4', true, 21, '2026-12-02'),
	v('1.21.3', true, 21, '2026-10-23'),
	v('1.21.1', true, 21, '2026-08-08'),
	v('1.20.6', true, 21, '2026-04-29'),
	v('1.20.4', true, 17, '2026-12-07'),
	v('1.19.4', true, 17, '2026-03-14'),
	v('1.18.2', true, 17, '2026-02-28'),
	v('1.16.5', true, 8, '2025-01-15')
];
export function versionsFor(software: string): McVersion[] {
	if (software === 'vanilla') return [v('25w02a', false, 21, '2026-12-20'), ...ALL];
	if (software === 'folia') return ALL.filter((x) => x.stable && /^1\.(21|20\.6)/.test(x.id));
	if (software === 'forge' || software === 'neoforge') return ALL.filter((x) => x.stable && !x.id.startsWith('1.16'));
	return ALL;
}

export const SOURCES: ContentSource[] = [
	{ id: 'modrinth', name: 'Modrinth', available: true, needs_key: false, key_set: false },
	{ id: 'hangar', name: 'Hangar', available: false, needs_key: false, key_set: false },
	{ id: 'curseforge', name: 'CurseForge', available: false, needs_key: true, key_set: false }
];

const PL = ['paper', 'spigot'];
const PLV = ['1.21.4', '1.21.3', '1.21.1', '1.20.6', '1.20.4'];
const FV = ['1.21.4', '1.21.3', '1.21.1', '1.20.6'];
const ONLY_SERVER = { client: 'unsupported', server: 'required' } as const;
const BOTH = { client: 'required', server: 'required' } as const;
const dep = (id: string, name: string, kind: 'required' | 'optional' | 'incompatible' = 'required') => ({ id, name, kind });
const plugin = (id: string, name: string, summary: string, author: string, downloads: number, version: string, deps: any[] = [], loaders = PL, mc = PLV): ContentHit => ({
	id, source: 'modrinth', name, summary, author, downloads, kind: 'plugin', loaders, mc_versions: mc, side: ONLY_SERVER, latest: { version, dependencies: deps }
});
const mod = (id: string, name: string, summary: string, author: string, downloads: number, version: string, side: ContentHit['side'], deps: any[] = [], loaders = ['fabric', 'quilt'], mc = FV): ContentHit => ({
	id, source: 'modrinth', name, summary, author, downloads, kind: 'mod', loaders, mc_versions: mc, side, latest: { version, dependencies: deps }
});
const FABRIC_API = dep('fabric-api', 'Fabric API');
export const HITS: ContentHit[] = [
	plugin('essentialsx', 'EssentialsX', 'Comandos básicos: casa, teletransporte, kits, economía y más.', 'EssentialsX', 41_200_000, '2.21.0'),
	plugin('luckperms', 'LuckPerms', 'Permisos y grupos con editor web. El estándar para dar rangos.', 'Luck', 18_400_000, '5.4.150', [], [...PL, 'folia', 'purpur']),
	plugin('worldedit', 'WorldEdit', 'Edita grandes zonas del mundo con comandos y selecciones.', 'EngineHub', 36_100_000, '7.3.9'),
	plugin('worldguard', 'WorldGuard', 'Protege zonas contra construcción y daño.', 'EngineHub', 24_700_000, '7.0.12', [dep('worldedit', 'WorldEdit')]),
	plugin('vault', 'Vault', 'Puente entre plugins de economía y permisos.', 'MilkBowl', 29_900_000, '1.7.3'),
	plugin('coreprotect', 'CoreProtect', 'Registra quién rompió o puso cada bloque y permite deshacerlo.', 'Intelli', 9_200_000, '23.0', [], PL, ['1.21.4', '1.21.3', '1.21.1']),
	plugin('chunky', 'Chunky', 'Pre-genera el mundo para evitar lag al explorar.', 'pop4959', 7_800_000, '1.4.28', [], [...PL, 'folia']),
	plugin('viaversion', 'ViaVersion', 'Deja entrar a jugadores con versiones más nuevas del juego.', 'ViaVersion', 22_300_000, '5.2.0', [], [...PL, 'folia']),
	plugin('spark', 'spark', 'Mide el rendimiento: dónde se va el tiempo del servidor.', 'lucko', 15_600_000, '1.10.119', [], [...PL, 'fabric', 'folia']),
	plugin('placeholderapi', 'PlaceholderAPI', 'Variables que otros plugins pueden mostrar (nombre, rango, nivel).', 'HelpChat', 12_800_000, '2.11.6'),
	plugin('discordsrv', 'DiscordSRV', 'Une el chat del juego con un canal de Discord.', 'DiscordSRV', 4_100_000, '1.29.0', [], PL, ['1.21.4', '1.21.1']),
	plugin('fabric-only-tool', 'Utilidad solo Fabric', 'Un plugin mal etiquetado, útil para ver cómo se avisa de la incompatibilidad.', 'ejemplo', 1200, '0.3', [], ['fabric']),
	mod('fabric-api', 'Fabric API', 'La base que casi todos los mods de Fabric necesitan.', 'modmuss50', 91_000_000, '0.115.0', BOTH),
	mod('lithium', 'Lithium', 'Optimiza la lógica del juego sin cambiar nada de lo que se ve.', 'CaffeineMC', 41_000_000, '0.14.3', BOTH, []),
	mod('ferritecore', 'FerriteCore', 'Reduce el uso de memoria del servidor y del cliente.', 'malte0811', 28_400_000, '7.1.1', BOTH, [], ['fabric', 'quilt', 'forge', 'neoforge']),
	mod('sodium', 'Sodium', 'Motor gráfico más rápido. Solo para jugadores: en un servidor no hace nada.', 'CaffeineMC', 78_200_000, '0.6.6', { client: 'required', server: 'unsupported' }),
	mod('iris', 'Iris Shaders', 'Shaders para el cliente. Solo para jugadores.', 'coderbot', 52_000_000, '1.8.1', { client: 'required', server: 'unsupported' }, [dep('sodium', 'Sodium')]),
	mod('carpet', 'Carpet', 'Herramientas para administrar y ajustar el servidor con precisión.', 'gnembon', 5_300_000, '1.4.147', { client: 'optional', server: 'required' }, []),
	mod('voicechat', 'Simple Voice Chat', 'Chat de voz cercano dentro del juego (abre un puerto UDP).', 'henkelmax', 19_900_000, '2.5.26', BOTH, [], ['fabric', 'quilt', 'forge', 'neoforge']),
	mod('create', 'Create', 'Máquinas, engranajes y contraptions. Pide NeoForge o Forge.', 'simibubi', 63_000_000, '6.0.4', BOTH, [], ['neoforge', 'forge'], ['1.21.1', '1.20.6']),
	mod('farmersdelight', 'Farmer’s Delight', 'Cocina y agricultura más profundas.', 'vectorwing', 31_000_000, '1.2.6', BOTH, [FABRIC_API], ['fabric', 'quilt'], ['1.21.1', '1.20.6'])
];

/** Los mods de cualquier modpack de la maqueta, con un caso de cada grupo y motivo. */
export const MOCK_PACK_MODS: ModpackMod[] = [
	{ name: 'Athena', file: 'athena-3.1.2.jar', group: 'unknown', why: 'undecided', by: ['Chipped'] },
	{ name: 'Chipped', file: 'chipped-3.0.7.jar', group: 'both' },
	{ name: 'Chunky', file: 'Chunky-1.3.146.jar', group: 'server' },
	{ name: 'Embeddium', file: 'embeddium-0.3.31.jar', group: 'client', why: 'store' },
	{ name: 'Freecam', file: 'freecam-1.2.1.jar', group: 'client', why: 'pack' },
	{ name: 'Lithostitched', file: 'lithostitched-1.4.4.jar', group: 'both', why: 'needed', by: ['Tectonic'] },
	{ name: 'Mod sin ficha', file: 'mod-sin-ficha.jar', group: 'unknown' },
	{ name: 'OptiFine', file: 'OptiFine_HD_U.jar', group: 'client', why: 'known' }
];

export const MODPACKS: ModpackHit[] = [
	{ id: 'aventura-de-cuevas', source: 'modrinth', name: 'Aventura de cuevas', summary: 'Exploración con cuevas enormes, jefes nuevos y herramientas ligeras.', author: 'equipo-ejemplo', downloads: 2_400_000, loader: 'Fabric', mc_version: '1.21.1', mods: 94 },
	{ id: 'tecno-isla', source: 'modrinth', name: 'Tecno Isla', summary: 'Empiezas en una isla y construyes fábricas automáticas.', author: 'equipo-ejemplo', downloads: 980_000, loader: 'NeoForge', mc_version: '1.21.1', mods: 142 },
	{ id: 'vanilla-plus-suave', source: 'modrinth', name: 'Vanilla+ suave', summary: 'Mejoras pequeñas y rendimiento; casi igual al juego base.', author: 'equipo-ejemplo', downloads: 5_100_000, loader: 'Fabric', mc_version: '1.21.4', mods: 38 },
	{ id: 'magia-antigua', source: 'modrinth', name: 'Magia antigua', summary: 'Hechizos, rituales y una dimensión nueva con ruinas.', author: 'equipo-ejemplo', downloads: 640_000, loader: 'Forge', mc_version: '1.20.6', mods: 117 }
];

export const CURSEFORGE_MODPACKS: ModpackHit[] = [
	{ id: '900001', source: 'curseforge', name: 'Granja voladora', summary: 'Islas en el cielo y granjas automáticas.', author: 'equipo-ejemplo', downloads: 1_300_000, loader: 'NeoForge', mc_version: '1.21.1', mods: 120 }
];
