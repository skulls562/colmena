// Energía (dormir y despertar), permiso para entrar y la regla del Firewall.
const power = {
	'action.sleep': 'Dormir',
	'action.wake': 'Despertar',
	'state.asleep': 'Dormido',
	'sleep.hint': 'Entra desde Minecraft o pulsa Despertar.',
	'sleep.asked': 'Se duerme guardando el mundo. «Encender al entrar» queda activado: entra desde Minecraft o pulsa Despertar.',
	'confirm.sleep.title': 'Dormir con jugadores conectados',
	'confirm.sleep': 'Hay {n} conectados. Se guardará el mundo y se cerrará.',
	'confirm.sleepOne': 'Hay 1 conectado. Se guardará el mundo y se cerrará.',
	'ask.label': 'Pedir permiso para entrar',
	'ask.on': 'Cada persona nueva pide permiso y tú decides.',
	'ask.off': 'No hay solicitudes de entrada.',
	'ask.risk': 'Entra cualquiera que tenga la dirección, también desde Internet. Compártela solo con quien conozcas.',
	'firewall.why': 'Para que tus amigos de la misma wifi puedan entrar, Windows va a pedirte permiso. Solo se abren los puertos de juego en tu red local; el panel sigue cerrado.',
	'firewall.need': 'Windows todavía no deja entrar desde otros equipos de tu red.',
	'firewall.allow': 'Permitir que entren desde mi red',
	'firewall.elsewhere': 'Abre Colmena en el equipo donde está instalado para dar el permiso.',
	'mc.cr.q.who.anyone': 'Entra cualquiera que tenga la dirección',
	'mc.cr.q.who.anyone.help': 'También amigos de fuera, sin listas ni solicitudes. Comparte la dirección solo con quien conozcas.'
};

export default power;
