// Guía «Úsalo en el celular». Se mezcla en es.ts. Los nombres de botones de Windows y del instalador van tal cual salen.
const phone = {
	'phone.open': 'Úsalo en el celular',
	'phone.lead': 'Para ver y manejar tu Colmena desde el teléfono. Con la misma wifi basta un navegador: no hay que instalar nada.',
	'phone.ready': 'Ya estás entrando por una dirección segura. Escanea el código con el teléfono y añádela a la pantalla de inicio.',
	'phone.readyTs': 'Esta dirección es de Tailscale: el teléfono necesita Tailscale encendido y con la misma cuenta.',

	'phone.open.title': '1. Abre Colmena a tu red de casa',
	'phone.open.done': 'Listo: ya estás entrando por la red, así que Colmena está abierta. Pasa al paso 2.',
	'phone.open.why': 'Al principio Colmena solo responde en este equipo. Hazlo solo en una wifi de tu confianza (tu casa, no la universidad ni un café): sin cifrado, quien esté en esa red podría ver tu contraseña.',
	'phone.open.installed': 'Si la instalaste para todos los usuarios (Windows)',
	'phone.open.installed1': 'Cierra Colmena: clic derecho en su icono junto al reloj, «Salir» y «Sí» (guarda los mundos).',
	'phone.open.installed2': 'Vuelve a ejecutar el instalador y marca «Permitir acceso desde la red local». Eso crea el permiso en el Firewall de Windows.',
	'phone.open.other': 'Portable, instalada solo para ti o Linux',
	'phone.open.portable': 'Portable: cierra Colmena, abre Abrir-Colmena.cmd con el Bloc de notas y añade al final de la línea:',
	'phone.open.user': 'Solo para ti: cierra Colmena, pulsa las teclas Windows + R y pega:',
	'phone.open.prompt': 'Si Windows pregunta si permites el acceso a colmena, acéptalo solo para redes privadas.',
	'phone.open.linux': 'Linux con el servicio: pon COLMENA_LISTEN=0.0.0.0:{port} en /etc/default/colmena, reinícialo y abre ese puerto a tu red en el cortafuegos.',

	'phone.scan.title': '2. Abre esta dirección en el teléfono',
	'phone.scan.same': 'El teléfono tiene que estar en la misma wifi que este equipo (no con los datos móviles).',
	'phone.scan.ip': 'IP de este equipo en tu red',
	'phone.scan.found': 'La tomamos de este equipo. Si no abre, compárala en Windows: Configuración, «Red e Internet», tu wifi, «Dirección IPv4».',
	'phone.scan.howto': 'No la sabemos desde aquí. En Windows: Configuración, «Red e Internet», tu wifi, «Dirección IPv4». Suele empezar por 192.168.',
	'phone.scan.bad': 'Escribe solo la IP de tu red, como 192.168.1.20.',
	'phone.scan.qr': 'Apunta la cámara del teléfono al código, o escribe la dirección en el navegador.',
	'phone.scan.qrLabel': 'Código QR de {url}',
	'phone.scan.login': '3. Entra con el mismo usuario y contraseña que en este equipo.',

	'phone.blocked.title': 'No carga en el teléfono',
	'phone.blocked.wifi': 'Misma red: no la wifi de invitados. Algunos routers no dejan que los aparatos se vean entre sí.',
	'phone.blocked.private': 'En Windows la red tiene que estar como «Privada»: Configuración, «Red e Internet», tu wifi, «Tipo de perfil de red». El permiso del panel no vale en redes «Públicas».',
	'phone.blocked.games': 'El botón «Permitir que entren desde mi red», el de los jugadores, abre los puertos de los juegos, no el del panel.',
	'phone.blocked.cancel': 'Si alguna vez le diste «Cancelar» al aviso de Windows, quedó un bloqueo: quítalo en «Permitir una aplicación a través del Firewall de Windows».',
	'phone.blocked.other': 'Un antivirus con cortafuegos propio o una VPN (en el equipo o en el teléfono) también pueden cortarlo.',
	'phone.blocked.ip': 'La IP puede cambiar al reiniciar el router. Si dejó de abrir, vuelve a mirarla.',

	'phone.cert.title': 'El teléfono avisa de que no es seguro',
	'phone.cert.http': 'Por la wifi y sin más ajustes, la dirección empieza por http:// y el navegador pone «No es seguro» junto a ella. Es verdad: no va cifrada. No hay ningún certificado que aceptar.',
	'phone.cert.https': 'Tu Colmena cifra con un certificado creado por ella misma, y el teléfono no lo conoce. Por eso avisa la primera vez.',
	'phone.cert.check': 'Antes de aceptar: en este equipo abre {url}, mira los detalles del certificado y comprueba que la huella SHA-256 es la misma que ves en el teléfono. Si no coincide, no sigas.',
	'phone.cert.ios': 'iPhone (Safari): «Mostrar detalles» y luego «visitar este sitio web».',
	'phone.cert.android': 'Android (Chrome): «Configuración avanzada» y luego «Acceder» a la dirección.',

	'phone.home.title': 'Ponerla en la pantalla de inicio',
	'phone.home.wifi': 'Por la wifi puedes guardarla en los favoritos del navegador. Instalarla como app (y recibir avisos) pide una dirección https de confianza: mira «Fuera de casa».',
	'phone.ios': 'iPhone: abre la dirección en Safari, Compartir y «Añadir a pantalla de inicio».',
	'phone.android': 'Android: abre la dirección en Chrome, menú ⋮ e «Instalar aplicación».',
	'phone.home.push': 'Los avisos se activan después en Cuenta, «Avisos en este dispositivo».',

	'phone.out.title': 'Fuera de casa',
	'phone.out.no': 'La dirección de la wifi no funciona fuera de casa ni con datos móviles. No abras el puerto del panel en el router.',
	'phone.out.ts': 'Con Tailscale (gratis) tienes una dirección https privada, solo para tus aparatos, sin abrir puertos. También sirve para instalarla como app.',
	'phone.found': 'Este equipo ya está en Tailscale ({ip}).',
	'phone.s1': 'Instala Tailscale en este equipo y en el teléfono, y entra en los dos con la misma cuenta.',
	'phone.s2': 'En este equipo abre PowerShell y ejecuta esto. Te dará una dirección https://…ts.net (si pide activar HTTPS, sigue su enlace):',
	'phone.s3': 'Cierra Colmena (icono junto al reloj, «Salir», «Sí») y ábrela así, con tu dirección:',
	'phone.s3other': 'La ruta de arriba es la de «todos los usuarios». Solo para ti: "$env:LOCALAPPDATA\\Programs\\Colmena\\colmena.exe". Portable: .\\colmena.exe con --data .\\datos, desde su carpeta. Linux: añade las dos opciones a COLMENA_ARGS.',
	'phone.s4': 'Deja esa ventana abierta: Colmena vive ahí (Ctrl+C la apaga guardando los mundos). Colmena no guarda estas opciones: hay que repetirlo después de reiniciar el equipo.',
	'phone.out.play': 'Esto es solo para manejar el panel. Para que tus amigos jueguen desde fuera, mira «Red y túnel» en cada servidor.',
	'phone.get': 'Descargar Tailscale'
} as const;

export default phone;
