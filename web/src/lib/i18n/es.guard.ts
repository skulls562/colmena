// Permiso de instalar y cambiar archivos (casilla por operador). Se mezcla en es.ts.
const guard = {
	'perm.needModify': 'Tu cuenta no tiene permiso para instalar ni cambiar archivos. Un administrador puede dártelo en Usuarios.',
	'admin.modify': 'Instalar contenido y cambiar archivos',
	'admin.modifyOf': 'Permitir a {name} instalar contenido y cambiar archivos',
	'admin.modifyHelp': 'Plugins, mods, datapacks y archivos son programas que se ejecutan en este equipo: dáselo solo a quien confiarías el equipo entero. Solo cuenta si el rol es operador.',
	'admin.modifyAlways': 'Puede instalar y cambiar archivos',
	'admin.modifyGiveTitle': 'Dejar que {name} instale y cambie archivos',
	'admin.modifyGiveLead': '{name} podrá subir plugins, mods y archivos, y con ellos ejecutar programas en este equipo: en la práctica equivale a un administrador. Confirma con tu contraseña.',
	'admin.modifyTakeTitle': 'Quitar a {name} el permiso de cambiar archivos',
	'admin.modifyTakeLead': '{name} seguirá encendiendo, apagando y usando la consola, los jugadores y las copias, pero no podrá instalar ni cambiar archivos. Lo que ya instaló se queda. Confirma con tu contraseña.',
	'admin.modifyGiven': '{name} ya puede instalar y cambiar archivos.',
	'admin.modifyTaken': '{name} ya no puede instalar ni cambiar archivos.',
	'admin.modifyInherited': 'Estos operadores vienen de una versión anterior y conservan el permiso de instalar y cambiar archivos: {names}. Decide si lo mantienen.',
	'admin.modifyReview': 'Sin revisar',
	'admin.modifyKeep': 'Mantener',
	'admin.confTitle': 'Juegos confinados',
	'admin.confLead': 'Un plugin o un mod es un programa. Confinado, un juego solo ve su carpeta y los programas del sistema: ni las claves de Colmena, ni sus datos, ni otras instancias.',
	'admin.conf.full': 'Activo: cada juego corre confinado a su carpeta.',
	'admin.conf.partial': 'Activo, pero este núcleo no impide que un plugin malicioso vacíe archivos de Colmena sin leerlos. Se arregla con Linux 6.2 o posterior.',
	'admin.conf.missing': 'No disponible: los juegos pueden leer los datos de Colmena y los de otras instancias.',
	'admin.conf.off': 'Apagado con --no-confine al arrancar Colmena: los juegos pueden leer sus datos y los de otras instancias.',
	'admin.conf.unsupported': 'No disponible en este sistema operativo (solo en Linux): los juegos pueden leer los datos de Colmena y los de otras instancias.',
	'admin.confRequire': 'No encender ningún juego que no quede confinado',
	'lib.modifyInherited': 'Hay operadores que conservan de una versión anterior el permiso de instalar y cambiar archivos: {names}.',
	'lib.modifyInheritedLink': 'Revisarlo en Usuarios'
} as const;

export default guard;
