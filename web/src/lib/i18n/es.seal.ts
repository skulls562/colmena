// Sello del plan, límite de peticiones a las tiendas y avisos de seguridad de la revisión (H1-H5). Se mezcla en es.ts.
const seal = {
	'seal.changed': 'El plan cambió desde la vista previa: revísalo de nuevo.',
	'rate.wait': 'Demasiadas búsquedas seguidas: espera {n} segundos.',
	'rate.waitOne': 'Demasiadas búsquedas seguidas: espera 1 segundo.',
	'rate.auto': 'Volverá a buscar sola al terminar la espera.',
	'rate.done': 'Ya puedes volver a buscar.',
	'rate.again': 'Buscar de nuevo',
	'rate.action': 'Demasiadas peticiones seguidas a las tiendas: espera {n} segundos y vuelve a intentarlo.',
	'rate.actionOne': 'Demasiadas peticiones seguidas a las tiendas: espera 1 segundo y vuelve a intentarlo.',
	'mc.ct.upTitle': 'Actualizar plugins y mods',
	'mc.ct.upLead': 'Esto es lo que se instalaría. Revísalo antes de aplicar.',
	'mc.ct.upLooking': 'Mirando qué cambiaría...',
	'mc.ct.upNothing': 'No hay nada que actualizar ahora.',
	'mc.ct.upAdds': 'Dependencias nuevas',
	'mc.ct.upSkipped': 'Se saltan',
	'mc.ct.upApply': 'Aplicar',
	'mc.ct.upApplying': 'Aplicando...',
	'admin.deleteProofTitle': 'Confirma para eliminar a {name}',
	'admin.deleteProofLead': 'La cuenta deja de existir y se cierran sus sesiones. No se puede deshacer. Confirma con tu contraseña.',
	'admin.secProofTitle': 'Confirma que quitas una protección',
	'admin.secProofLead': 'Dejar de exigir la verificación en dos pasos o los juegos confinados, o permitir crear cuentas desde fuera, baja la protección de Colmena. Confirma con tu contraseña.',
	'files.secretHint': 'Puede tener claves: quien solo mira no puede abrirlo.',
	'files.secretTitle': 'Este archivo puede tener claves',
	'files.secretBody': 'El dueño de este servidor te dejó solo mirar, y así el servidor no te lo enseña.'
} as const;
export default seal;
