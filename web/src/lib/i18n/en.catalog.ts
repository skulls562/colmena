// Traducciones al inglés de los catálogos que Go genera en español:
// - `internal/mc/props/catalog.go` (Label, Description, Locked por Setting.Key)
// - `internal/mc/versions/versions.go` (Software.Description por Software.ID)

export const TEMPLATES_EN: Record<string, string> = {
	'minecraft-java': 'Minecraft Java server: official, with plugins or with mods.',
	testgame: 'A fake server to try Colmena without downloading anything.'
};

export type PropCatalogField = 'label' | 'description' | 'locked';

export interface PropCatalogText {
	label: string;
	description?: string;
	locked?: string;
}

const RECENT_NOTE = 'Recent Minecraft setting. Leave it as is unless you know why you need it.';

export const PROPS_EN: Record<string, PropCatalogText> = {
	motd: {
		label: 'Welcome message',
		description: 'Shown under the server name in the Minecraft server list. Supports two lines and § color codes.'
	},
	difficulty: {
		label: 'Difficulty',
		description: 'In peaceful there are no monsters; in hard hunger can kill you.'
	},
	gamemode: {
		label: 'Game mode',
		description: 'The mode new players start with.'
	},
	'max-players': {
		label: 'Max players',
		description: 'How many players can be online at once.'
	},
	pvp: {
		label: 'Player vs. player',
		description: 'Lets players hurt each other. Since Minecraft 1.21.9 this is a world rule (gamerule).'
	},
	'online-mode': {
		label: 'Verify Minecraft accounts',
		description: 'Only purchased, verified accounts can join. If you turn it off, anyone can join under someone else’s name, including an operator’s.'
	},
	'white-list': {
		label: 'Whitelist',
		description: 'Only players you add to the list can join. On by default since Minecraft 26.3.'
	},
	'view-distance': {
		label: 'View distance',
		description: 'How many chunks each player sees. This has the biggest performance impact: lower it if the server lags.'
	},
	'simulation-distance': {
		label: 'Simulation distance',
		description: 'How many chunks around a player mobs move and crops grow.'
	},
	'server-port': {
		label: 'Port',
		description: 'The port players connect to.',
		locked: 'Assigned by Colmena; change it in the instance ports.'
	},
	'level-seed': {
		label: 'Seed',
		description: 'Determines how the world is generated. Only matters when creating it: changing it later does not affect an existing world.'
	},
	'level-name': {
		label: 'World folder',
		description: 'The world to open. If it does not exist, a new one is created.'
	},

	hardcore: {
		label: 'Hardcore',
		description: 'Anyone who dies becomes a spectator.'
	},
	'force-gamemode': {
		label: 'Force game mode',
		description: 'Resets every player to the default game mode when they join.'
	},
	'enforce-whitelist': {
		label: 'Kick players removed from whitelist',
		description: 'Immediately kicks anyone you remove from the list.'
	},
	'spawn-protection': {
		label: 'Spawn protection',
		description: 'Radius in blocks where only operators can build. 0 disables it.'
	},
	'player-idle-timeout': {
		label: 'Kick when idle',
		description: 'Minutes without moving before a player is kicked. 0 disables kicking.'
	},
	'pause-when-empty-seconds': {
		label: 'Pause when empty',
		description: 'Seconds the server waits empty before pausing. 0 or less never pauses.'
	},
	'allow-flight': {
		label: 'Allow flight',
		description: 'Does not kick players for flying in survival. Needed by many mods and plugins.'
	},
	'allow-nether': {
		label: 'Allow the Nether',
		description: 'Portals lead to the Nether.'
	},
	'enable-command-block': {
		label: 'Command blocks',
		description: 'Allows command blocks to work.'
	},
	'spawn-monsters': {
		label: 'Monsters',
		description: 'Monsters spawn.'
	},
	'spawn-animals': {
		label: 'Animals',
		description: 'Animals spawn.'
	},
	'spawn-npcs': {
		label: 'Villagers',
		description: 'Villagers spawn.'
	},
	'generate-structures': {
		label: 'Generate structures',
		description: 'Villages, temples and other structures in newly generated areas.'
	},
	'level-type': {
		label: 'World type',
		description: 'minecraft:normal, minecraft:flat, minecraft:large_biomes, minecraft:amplified or a mod type. Only matters when creating the world.'
	},
	'generator-settings': {
		label: 'Generator settings',
		description: 'JSON for flat or custom worlds. Only matters when creating the world.'
	},
	'max-world-size': {
		label: 'Maximum world radius',
		description: 'In blocks.'
	},
	'initial-enabled-packs': {
		label: 'Datapacks enabled on world creation',
		description: 'Comma-separated.'
	},
	'initial-disabled-packs': {
		label: 'Datapacks disabled on world creation',
		description: 'Comma-separated.'
	},

	'server-ip': {
		label: 'Listen address',
		description: 'Leave empty to accept connections on any network of this machine.'
	},
	'enable-status': {
		label: 'Show as online',
		description: 'Responds to the server list.'
	},
	'enable-legacy-status': {
		label: 'Respond to very old clients',
		description: 'Replies to server list pings from older versions.'
	},
	'hide-online-players': {
		label: 'Hide online players',
		description: 'The server list does not show player names.'
	},
	'status-heartbeat-interval': {
		label: 'Status heartbeat interval',
		description: 'Seconds between heartbeats to the management service. 0 disables it.'
	},
	'status-contact-details': {
		label: 'Contact details',
		description: RECENT_NOTE
	},
	'prevent-proxy-connections': {
		label: 'Reject proxies and VPNs',
		description: 'Compares the player’s IP address with the one seen by Mojang.'
	},
	'enforce-secure-profile': {
		label: 'Require signed chat',
		description: 'Only players with a Mojang-signed chat profile can join.'
	},
	'accepts-transfers': {
		label: 'Accept transfers',
		description: 'Allows players transferred from another server.'
	},
	'allowed-connection-ids': {
		label: 'Allowed connections',
		description: RECENT_NOTE
	},
	'key-rotation-period-seconds': {
		label: 'Key rotation period',
		description: RECENT_NOTE
	},
	'network-compression-threshold': {
		label: 'Network compression',
		description: 'Packet size in bytes above which data is compressed. -1 disables it.'
	},
	'rate-limit': {
		label: 'Packet rate limit',
		description: 'Packets per second before a player is kicked. 0 disables it.'
	},
	'log-ips': {
		label: 'Log IP addresses',
		description: 'Records each player’s IP address in the server log.'
	},
	'chat-spam-threshold-seconds': {
		label: 'Chat spam threshold',
		description: 'Margin in seconds before kicking for sending too many chat messages.'
	},
	'command-spam-threshold-seconds': {
		label: 'Command spam threshold',
		description: 'Margin in seconds before kicking for repeating commands.'
	},
	'use-native-transport': {
		label: 'Linux optimized networking',
		description: 'Uses Linux’s native networking stack.'
	},

	'op-permission-level': {
		label: 'Operator permission level',
		description: '1 can edit spawn, 2 can use cheats, 3 manages players and 4 can stop the server.'
	},
	'function-permission-level': {
		label: 'Function permission level',
		description: 'What datapack functions are allowed to do.'
	},
	'broadcast-console-to-ops': {
		label: 'Broadcast console to operators',
		description: 'Operators see in-game what is run from the console.'
	},
	'broadcast-rcon-to-ops': {
		label: 'Broadcast RCON to operators',
		description: 'Operators see in-game what is run over RCON.'
	},

	'resource-pack': {
		label: 'Resource pack',
		description: 'URL of a zip file offered to players when they join.'
	},
	'resource-pack-id': {
		label: 'Resource pack ID',
		description: 'UUID, optional.'
	},
	'resource-pack-sha1': {
		label: 'Resource pack checksum',
		description: 'SHA-1 of the zip file: 40 hexadecimal characters.'
	},
	'require-resource-pack': {
		label: 'Require resource pack',
		description: 'Kicks anyone who declines it.'
	},
	'resource-pack-prompt': {
		label: 'Resource pack prompt',
		description: 'Message in JSON format.'
	},
	'enable-code-of-conduct': {
		label: 'Code of conduct',
		description: 'Shows the rules from the codeofconduct folder before joining.'
	},
	'bug-report-link': {
		label: 'Bug report link',
		description: 'Shown to players who get disconnected.'
	},
	'text-filtering-config': {
		label: 'Text filter',
		description: 'Configuration for a chat filtering service.'
	},
	'text-filtering-version': {
		label: 'Text filter version',
		description: 'Format used by the filtering service.'
	},

	'max-tick-time': {
		label: 'Max tick time',
		description: 'Milliseconds before the server is considered frozen and shut down. -1 never shuts it down.'
	},
	'entity-broadcast-range-percentage': {
		label: 'Entity broadcast range',
		description: 'Percentage. Lowering it saves bandwidth.'
	},
	'max-chained-neighbor-updates': {
		label: 'Max chained neighbor updates',
		description: 'Limit on consecutive block updates. A negative number removes the limit.'
	},
	'sync-chunk-writes': {
		label: 'Safe world writes',
		description: 'Waits for the disk to confirm each write: slower, but a power outage will not corrupt the world.'
	},
	'region-file-compression': {
		label: 'World compression',
		description: 'deflate uses less space; lz4 uses less CPU.'
	},
	'enable-jmx-monitoring': {
		label: 'JMX monitoring',
		description: 'Exposes metrics for Java monitoring tools.'
	},

	'enable-query': {
		label: 'GameSpy query',
		description: 'Responds to server listing sites. Colmena does not reserve its port.'
	},
	'query.port': {
		label: 'Query port',
		description: 'UDP. Colmena does not reserve it.'
	},
	'enable-rcon': {
		label: 'RCON',
		description: 'Unencrypted remote console. Colmena does not need it: do not expose it to the internet.'
	},
	'rcon.port': {
		label: 'RCON port',
		description: 'Colmena does not reserve it.'
	},
	'rcon.password': {
		label: 'RCON password',
		description: 'Not shown again.'
	},
	'management-server-enabled': {
		label: 'Minecraft management service',
		description: 'Lets other programs manage the server. Colmena does not need it.'
	},
	'management-server-host': {
		label: 'Management service host'
	},
	'management-server-port': {
		label: 'Management service port',
		description: '0 picks a free port.'
	},
	'management-server-secret': {
		label: 'Management service secret',
		description: 'Created by Minecraft. Not shown again.'
	},
	'management-server-allowed-origins': {
		label: 'Management service allowed origins',
		description: 'Sites allowed to use it, comma-separated.'
	},
	'management-server-tls-enabled': {
		label: 'Encrypt the management service'
	},
	'management-server-tls-keystore': {
		label: 'Management service keystore',
		description: 'Path to a PKCS12 file.'
	},
	'management-server-tls-keystore-password': {
		label: 'Keystore password',
		description: 'Not shown again.'
	}
};

export const SOFTWARE_EN: Record<string, string> = {
	vanilla: 'Mojang’s official server, with no plugins or mods.',
	paper: 'The most popular choice for plugins: fast, stable and compatible with Bukkit and Spigot plugins.',
	purpur: 'Paper with many more gameplay settings. Runs the same plugins.',
	folia: 'Splits the world into regions for huge player counts. Only supports plugins made for it, and backups are best taken while stopped.',
	fabric: 'Lightweight mod loader that updates quickly with each release.',
	quilt: 'A fork of Fabric; also loads most of its mods.',
	neoforge: 'Continuation of Forge for large mods on recent versions.',
	forge: 'The classic mod loader, with the largest library for older versions.'
};
