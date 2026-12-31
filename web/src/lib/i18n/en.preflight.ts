// Traducciones al inglés de las comprobaciones previas que Go genera en español:
// - `internal/mc/server/inspect.go`
// - `internal/mc/preflight/preflight.go`
// Se buscan por `Check.Code` (y por `Check.ID` como respaldo para las comprobaciones sin variantes).

import type { DiagnosticTextFn } from './en.doctor';

export interface PreflightCheckText {
	title: DiagnosticTextFn;
	detail: DiagnosticTextFn;
	fix?: DiagnosticTextFn;
}

const ROUTER_NOTE = 'To join from the internet without a tunnel, that port must be forwarded on the router, and Colmena cannot check that from inside.';

export const PREFLIGHT_CHECKS_EN: Record<string, PreflightCheckText> = {
	'eula.ok': {
		title: 'EULA accepted',
		detail: 'Mojang’s terms of use were accepted.'
	},
	'eula.missing': {
		title: 'EULA not accepted',
		detail: 'Minecraft will not start until Mojang’s terms of use are accepted.',
		fix: 'Read them at https://aka.ms/MinecraftEULA and accept them in Settings.'
	},

	'version.mismatch': {
		title: 'A different version is selected',
		detail: (p) => (p.installed && p.wanted ? `${p.installed} is installed, while Settings specifies ${p.wanted}.` : undefined),
		fix: 'Stop the server, take a backup, and reinstall it.'
	},
	'version.installed': {
		title: (p) => p.name || undefined,
		detail: (p) => (p.build ? `Build ${p.build}.` : undefined)
	},
	'version.not_installed': {
		title: 'Not installed',
		detail: 'The server has not been downloaded yet.',
		fix: 'Wait for the installation to finish or run it again.'
	},
	'version.check_failed': {
		title: 'Could not check the version',
		detail: (p) => p.error || undefined,
		fix: 'Check your internet connection. An already installed server will still start.'
	},
	'version.stable': {
		title: (p) => p.name || undefined,
		detail: 'A stable build is available.'
	},
	'version.stable_offline': {
		title: (p) => p.name || undefined,
		detail: 'Based on the last cached data; currently offline.'
	},
	'version.retired': {
		title: (p) => p.name || undefined,
		detail: 'Its source no longer offers this version: it works, but will not receive fixes.',
		fix: 'Take a backup and switch to a version from the list.'
	},
	'version.unavailable': {
		title: 'That version cannot be installed',
		detail: (p) => (p.software && p.version ? `${p.software} has no stable build for ${p.version}.` : undefined),
		fix: 'Choose another version from the list.'
	},

	'java.ready_managed': {
		title: (p) => (p.major ? `Java ${p.major} ready` : undefined),
		detail: (p) => (p.version ? `Downloaded by Colmena: ${p.version}.` : 'Downloaded by Colmena for this server without touching system Java.')
	},
	'java.ready_system': {
		title: (p) => (p.major ? `Java ${p.major} ready` : undefined),
		detail: (p) => (p.version ? `Already on this machine: ${p.version}.` : undefined)
	},
	'java.unavailable': {
		title: (p) => (p.major ? `Java ${p.major} is missing` : undefined),
		detail: (p) => p.error || undefined,
		fix: (p) => (p.major ? `Connect to the internet or install Java ${p.major} manually.` : undefined)
	},
	'java.missing': {
		title: (p) => (p.major ? `Java ${p.major} is missing` : undefined),
		detail: 'This server needs it and it is no longer on this machine.',
		fix: 'Reinstall the server: Colmena downloads it automatically.'
	},
	'java.will_download': {
		title: (p) => (p.major ? `Java ${p.major} will be downloaded` : undefined),
		detail: 'Colmena downloads it during installation without touching system Java.'
	},

	'port.in_use_self': {
		title: (p) => (p.port ? `Port ${p.port}` : undefined),
		detail: 'Currently used by this server.'
	},
	'port.busy': {
		title: (p) => (p.port ? `Port ${p.port} is in use` : undefined),
		detail: 'Another program on this machine is using it.',
		fix: 'Close it or change the server port.'
	},
	'port.free': {
		title: (p) => (p.port ? `Port ${p.port} is free` : undefined),
		detail: 'No other program on this machine is using it.'
	},

	'ram.limit_too_low': {
		title: 'RAM limit is too low',
		detail: (p) => (p.limit ? `The server cannot exceed ${p.limit} MB.` : undefined),
		fix: (p) => (p.min ? `Raise it to at least ${p.min} MB.` : undefined)
	},
	'ram.limit_clips': {
		title: 'RAM limit cuts down game memory',
		detail: (p) => (p.ram && p.limit && p.heap ? `${p.ram} MB was requested for the game, but a ${p.limit} MB limit only leaves room for ${p.heap} MB.` : undefined),
		fix: (p) => (p.suggest ? `Raise the limit to ${p.suggest} MB or remove it.` : undefined)
	},
	'ram.running': {
		title: (p) => (p.ram ? `${p.ram} MB for the game` : undefined),
		detail: 'The server is already running.'
	},
	'ram.exceeds_total': {
		title: 'Not enough RAM',
		detail: (p) => (p.need && p.total ? `About ${p.need} MB is needed and this machine has ${p.total} MB.` : undefined),
		fix: 'Lower the game memory in Settings.'
	},
	'ram.low_free': {
		title: 'Low free RAM',
		detail: (p) => (p.need && p.free ? `About ${p.need} MB is needed and ${p.free} MB is currently free.` : undefined),
		fix: 'Close other programs or lower the game memory.'
	},
	'ram.not_enough_free': {
		title: 'Not enough free RAM to start',
		detail: (p) =>
			p.need && p.free && p.total
				? `About ${p.need} MB is needed and only ${p.free} MB of this machine’s ${p.total} MB is free: it would fail to start or make the machine unusable.`
				: undefined,
		fix: 'Close other programs or lower the game memory.'
	},
	'ram.ok': {
		title: (p) => (p.heap ? `${p.heap} MB for the game` : undefined),
		detail: (p) => (p.need ? `Will use about ${p.need} MB in total.` : undefined)
	},

	'disk.unknown': {
		title: 'Could not measure disk space',
		detail: 'The system did not report how much space is left.'
	},
	'disk.bad': {
		title: 'Disk almost full',
		detail: (p) => (p.gb ? `${p.gb} GB left. The world could get corrupted while saving.` : undefined),
		fix: 'Free up space before starting.'
	},
	'disk.low': {
		title: 'Low disk space',
		detail: (p) => (p.gb ? `${p.gb} GB left.` : undefined),
		fix: 'Free up space: worlds and backups grow over time.'
	},
	'disk.ok': {
		title: 'Disk space available',
		detail: (p) => (p.gb ? `${p.gb} GB left.` : undefined)
	},

	'online_mode.off': {
		title: 'Anyone can join with any name',
		detail: 'Minecraft accounts are not verified: someone can join using an operator’s name.',
		fix: 'Turn on “Verify Minecraft accounts” in Settings or use the allowlist.'
	},
	'online_mode.off_preflight': {
		title: 'Anyone can join with any name',
		detail: 'Minecraft accounts are not verified: someone can join using an operator’s name.',
		fix: 'Turn on “Verify Minecraft accounts” or use “Ask before joining”, which also checks where each player connects from.'
	},
	'online_mode.off_whitelist': {
		title: 'Anyone can join with any name',
		detail: 'Minecraft accounts are not verified: someone can join using an operator’s name. The allowlist does not prevent this: it only checks the name.',
		fix: 'Turn on “Verify Minecraft accounts” or use “Ask before joining”, which also checks where each player connects from.'
	},

	'proxy_protocol.gated': {
		title: 'Nobody will be able to join',
		detail: '“proxy-protocol” is set to true in config/paper-global.yml and the game drops anyone arriving through the join approval.',
		fix: 'Turn on “Pass each player’s real IP to the game” under “Network and tunnel”, or set it to false.'
	},
	'proxy_protocol.direct': {
		title: 'The game expects a proxy in front',
		detail: '“proxy-protocol” is set to true in config/paper-global.yml: your friends cannot join directly and, if the port is open to the network, anyone can spoof their address.',
		fix: 'If you do not use a proxy in front, set it to false.'
	},

	'gate.block_proxies': {
		title: 'Nobody will be able to join',
		detail: '“Reject proxies and VPNs” is enabled, and with “Ask before joining” all connections arrive from this machine.',
		fix: 'Turn it off in Advanced settings.'
	},
	'gate.offline': {
		title: 'Only people you approve can join, by connection',
		detail: 'Minecraft accounts are not verified: names can be spoofed, so what really decides is the address they connect from.',
		fix: 'Approve only people you know are trying to join right now, or turn on “Verify Minecraft accounts”.'
	},
	'gate.ok': {
		title: 'Only people you approve can join',
		detail: 'The join approval receives players and the server only listens on this machine.'
	},

	'whitelist.empty': {
		title: 'Nobody can join yet',
		detail: 'The allowlist is on and empty. Starting with Minecraft 26.3 it ships that way by default.',
		fix: 'Add your players to the allowlist or turn it off in Settings.'
	},

	'world.newer': {
		title: 'The world is from a newer version',
		detail: (p) =>
			p.world && p.world_version && p.server_version
				? `“${p.world}” was saved with Minecraft ${p.world_version} and this server is ${p.server_version}: opening it would corrupt it.`
				: undefined,
		fix: 'Do not start it: update the server, restore an earlier backup, or start a new world.'
	},

	'settings.unread': {
		title: 'Some settings no longer do anything',
		detail: (p) => {
			if (!p.mc || !p.keys) return undefined;
			const list = p.more ? `${p.keys} and ${p.more} more` : p.keys;
			return `Minecraft ${p.mc} does not read ${list} in server.properties. Some of them are now world rules (gamerule).`;
		},
		fix: 'Remove them to avoid confusion; the server works the same.'
	},

	'access.open_internet': {
		title: 'Exposed to the internet with no filter',
		detail: 'Anyone who knows the tunnel address can join.',
		fix: 'Choose “Ask before joining” or the allowlist under Network and tunnel.'
	},

	'reach.tunnel_open': {
		title: 'Reachable from the internet via tunnel',
		detail: (p) => (p.address ? `Your friends join using ${p.address}.` : undefined)
	},
	'reach.loopback': {
		title: 'Only reachable from this machine',
		detail: (p) => (p.host ? `The server is listening on ${p.host}.` : undefined),
		fix: 'Leave “Listen address” empty in Advanced settings.'
	},
	'reach.non_local': {
		title: 'Network reach not checked',
		detail: (p) => (p.host ? `The configured address (${p.host}) does not belong to this machine, so no connection is attempted. ${ROUTER_NOTE}` : undefined)
	},
	'reach.stopped': {
		title: 'Will be checked once started',
		detail: (p) => (p.where ? `Once the server is running, Colmena checks if it responds on ${p.where}. ${ROUTER_NOTE}` : undefined)
	},
	'reach.stopped_tunnel': {
		title: 'Will be checked once started',
		detail: (p) => (p.where ? `The tunnel opens when the server starts. Once the server is running, Colmena checks if it responds on ${p.where}. ${ROUTER_NOTE}` : undefined)
	},
	'reach.timeout': {
		title: 'Network check timed out',
		detail: ROUTER_NOTE
	},
	'reach.lan_unreachable': {
		title: 'Not responding on the local network',
		detail: (p) => {
			if (!p.where) return undefined;
			const who = p.who === 'gate' ? 'The join approval' : 'The server';
			return `${who} is running, but ${p.where} is not reachable.`;
		},
		fix: 'Check this machine’s firewall and “Listen address”.'
	},
	'reach.tunnel_closed': {
		title: 'The tunnel is not open',
		detail: (p) => (p.where ? `Responding on ${p.where}, but not on the public address.${p.error ? ` ${p.error}` : ''}` : undefined),
		fix: 'Check the tunnel status under Network and tunnel.'
	},
	'reach.public_ip': {
		title: 'This machine is directly on the internet',
		detail: (p) => (p.where ? `Responding on ${p.where}, which is a public address. If your ISP or a firewall blocks that port, it cannot be detected from here.` : undefined)
	},
	'reach.lan_ok': {
		title: 'Reachable on your network; internet untested',
		detail: (p) => (p.where ? `Responding on ${p.where}. ${ROUTER_NOTE}` : undefined)
	}
};

/** Comprobaciones con una sola variante: sirven también si llega sin `code`. */
export const PREFLIGHT_BY_ID_EN: Record<string, PreflightCheckText> = {
	whitelist: PREFLIGHT_CHECKS_EN['whitelist.empty'],
	world: PREFLIGHT_CHECKS_EN['world.newer'],
	settings: PREFLIGHT_CHECKS_EN['settings.unread'],
	access: PREFLIGHT_CHECKS_EN['access.open_internet']
};
