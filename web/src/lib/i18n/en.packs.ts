// Modpacks: which side each mod is for and what is left out. Merged into en.ts.
const packs = {
	'mc.pk.toInstall': 'Mods for the server: {n}.',
	'mc.pk.serverPack': 'Using the server pack published by its author.',
	'mc.pk.group.both': 'Client and server: {n}',
	'mc.pk.group.server': 'Server only: {n}',
	'mc.pk.group.client': 'Client only, not installed: {n}',
	'mc.pk.group.unknown': 'Unknown: {n}',
	'mc.pk.help.both': 'They are installed. Your players usually need them too.',
	'mc.pk.help.server': 'They are installed. Your players do not need them.',
	'mc.pk.help.client': 'They only work in the game of whoever joins. On a server they do nothing or crash it.',
	'mc.pk.help.unknown': 'They are installed, because nobody says which side they are for. They are checked again once downloaded: any that turns out to be client-only is left out and listed in the audit.',
	'mc.pk.why.pack': 'according to the modpack',
	'mc.pk.why.store': 'according to its store',
	'mc.pk.why.file': 'according to the mod itself',
	'mc.pk.why.known': 'known not to work on servers',
	'mc.pk.why.needed': 'looks client-only, but {by} needs it',
	'mc.pk.why.undecided': 'looks client-only, but {by} asks for it',
	'mc.pk.leftOut': 'Modpack mods not installed because they are client-only: {n}',
	'mc.pk.leftOutHelp': 'Nothing is missing: the server does not need them. Your players have them if they install the modpack in their game.',
	'mc.pk.openAudit': 'See it in the audit'
} as const;
export default packs;
