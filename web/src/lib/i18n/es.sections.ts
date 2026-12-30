// Secciones generales del menú: Jugadores, Copias y Archivos de todos los servidores. Se mezcla en es.ts.
const sections = {
	'sec.back': 'Ver mis servidores',
	'sec.players.lead': 'Los jugadores de todos tus servidores de Minecraft.',
	'sec.players.empty': 'Ningún servidor de Minecraft en el que puedas llevar a los jugadores',
	'sec.players.filter': 'Servidor',
	'sec.players.all': 'Todos los servidores',
	'sec.players.online': '{n} conectados',
	'sec.players.onlineOne': '1 conectado',
	'sec.players.manage': 'Añadir o vetar',
	'sec.players.manageFor': 'Añadir o vetar jugadores en {name}',
	'sec.players.none': 'Todavía no ha entrado nadie.',
	'admin.heads.title': 'Cabezas de los jugadores',
	'admin.heads.lead': 'Para enseñar la skin de cada jugador de Minecraft, Colmena manda su nombre a Mojang. Apagado, ningún nombre sale de este equipo y se ven cabezas dibujadas aquí.',
	'admin.heads.label': 'Usar la skin de cada jugador',
	'sec.backups.lead': 'Las copias de todos tus servidores. Abre uno para crear, restaurar o descargar.',
	'sec.backups.empty': 'Ningún servidor del que puedas ver las copias',
	'sec.backups.count': '{n} copias',
	'sec.backups.countOne': '1 copia',
	'sec.backups.open': 'Ver copias',
	'sec.backups.cloudOn': 'Google Drive conectado.',
	'sec.backups.cloudOff': 'Sin Google Drive: las copias quedan solo en este equipo.',
	'sec.backups.cloudBroken': 'Google Drive dejó de responder: hay que volver a conectarlo.',
	'sec.backups.cloudGo': 'Ajustes de la nube',
	'sec.files.lead': 'Elige un servidor para abrir sus archivos.',
	'sec.files.empty': 'Ningún servidor del que puedas ver los archivos',
	'sec.files.open': 'Abrir'
} as const;

export default sections;
