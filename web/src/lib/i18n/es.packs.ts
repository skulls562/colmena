// Modpacks: de qué lado es cada mod y qué se deja fuera. Se mezcla en es.ts.
const packs = {
	'mc.pk.toInstall': 'Mods para el servidor: {n}.',
	'mc.pk.serverPack': 'Se usa el paquete para servidores que publica su autor.',
	'mc.pk.group.both': 'Cliente y servidor: {n}',
	'mc.pk.group.server': 'Solo servidor: {n}',
	'mc.pk.group.client': 'Solo cliente, no se instalan: {n}',
	'mc.pk.group.unknown': 'Sin dato: {n}',
	'mc.pk.help.both': 'Se instalan. Tus jugadores también suelen necesitarlos.',
	'mc.pk.help.server': 'Se instalan. Tus jugadores no los necesitan.',
	'mc.pk.help.client': 'Solo sirven en el juego de quien entra. En un servidor no hacen nada o lo hacen caer.',
	'mc.pk.help.unknown': 'Se instalan, porque nadie dice de qué lado son. Se vuelven a mirar al descargarlos: si alguno resulta ser de cliente, se deja fuera y queda apuntado en la revisión.',
	'mc.pk.why.pack': 'lo dice el modpack',
	'mc.pk.why.store': 'lo dice su tienda',
	'mc.pk.why.file': 'lo dice el propio mod',
	'mc.pk.why.known': 'se sabe que no funciona en servidores',
	'mc.pk.why.needed': 'parece de cliente, pero lo necesita {by}',
	'mc.pk.why.undecided': 'parece de cliente, pero lo pide {by}',
	'mc.pk.leftOut': 'Del modpack no se instalaron, por ser solo de cliente: {n}',
	'mc.pk.leftOutHelp': 'No falta nada: el servidor no los necesita. Tus jugadores los tienen si instalan el modpack en su juego.',
	'mc.pk.openAudit': 'Ver en la revisión'
} as const;
export default packs;
