// General menu sections: Players, Backups and Files across all servers. Merged into en.ts.
const sections: Record<string, string> = {
	'sec.back': 'See my servers',
	'sec.players.lead': 'The players of all your Minecraft servers.',
	'sec.players.empty': 'No Minecraft server where you can manage players',
	'sec.players.filter': 'Server',
	'sec.players.all': 'All servers',
	'sec.players.online': '{n} online',
	'sec.players.onlineOne': '1 online',
	'sec.players.manage': 'Add or ban',
	'sec.players.manageFor': 'Add or ban players on {name}',
	'sec.players.none': 'Nobody has joined yet.',
	'admin.heads.title': 'Player heads',
	'admin.heads.lead': 'To show each Minecraft player’s skin, Colmena sends their name to Mojang. When off, no name leaves this computer and you see heads drawn here.',
	'admin.heads.label': 'Use each player’s skin',
	'sec.backups.lead': 'The backups of all your servers. Open one to create, restore or download.',
	'sec.backups.empty': 'No server whose backups you can see',
	'sec.backups.count': '{n} backups',
	'sec.backups.countOne': '1 backup',
	'sec.backups.open': 'View backups',
	'sec.backups.cloudOn': 'Google Drive connected.',
	'sec.backups.cloudOff': 'No Google Drive: backups stay on this computer only.',
	'sec.backups.cloudBroken': 'Google Drive stopped answering: connect it again.',
	'sec.backups.cloudGo': 'Cloud settings',
	'sec.files.lead': 'Pick a server to open its files.',
	'sec.files.empty': 'No server whose files you can see',
	'sec.files.open': 'Open'
};

export default sections;
