# Seguridad

Este documento explica, sin jerga, de qué intenta protegerte Colmena, qué hace para lograrlo y, sobre todo, **qué no
hace**. Si encuentras un fallo, mira [SECURITY.md](../SECURITY.md) para saber cómo reportarlo.

Colmena gestiona programas ajenos (servidores de juegos) con permisos de tu equipo. Eso la convierte en un blanco
interesante: quien controle Colmena controla esos programas. Por eso la regla de partida es **cerrado por defecto**.

## Modelo de amenazas

| ¿Quién o qué? | ¿Qué podría intentar? | ¿Qué hace Colmena? |
|---|---|---|
| Alguien de tu red | Abrir tu panel, adivinar contraseñas, quedarse con la primera cuenta | Escucha solo en `127.0.0.1` salvo que tú lo cambies. **El alta de la primera cuenta no pide ningún código:** hasta que la crees, el primero que llegue a la página se queda con el panel. Créala nada más arrancar, o con `colmena init` con Colmena cerrada, antes de abrirla a la red. Límite de intentos de acceso (5 fallos por usuario y dirección, y 20 por dirección, cada 15 minutos). **Detrás de un proxy hace falta `--trust-proxy`**: sin ella todos comparten dirección y cualquiera puede dejar a los demás sin entrar; Colmena avisa si falta ([INSTALACION.md](INSTALACION.md#detrás-de-un-proxy-con-https)). |
| Una página web maliciosa abierta en tu navegador | Usar tu sesión de Colmena sin que lo notes (CSRF) o engañar al navegador para que trate a Colmena como un sitio ajeno (DNS rebinding) | Cookie de sesión `HttpOnly` y `SameSite=Strict`. Toda petición que cambia algo (y la apertura de la consola en vivo) exige un `Origin` igual a la dirección por la que entraste. Se rechazan `Host` que no sean `localhost` o una IP (o tu `--public-url`). Encabezados de seguridad y una política de contenido (CSP) estrictos; sin recursos externos. |
| Una plantilla o un archivo descargado con malas intenciones | Ejecutar comandos en tu equipo, salirse de la carpeta de la instancia, hacer que Colmena llame a tu red interna | Los comandos salen **solo** de la plantilla, nunca de un valor que escribe el usuario, y nunca pasan por un shell (se prohíben `.bat`, `.cmd`, `.ps1`, `.sh` como programa). Las rutas se validan y los archivos se abren con `os.Root`, que impide salir de la carpeta incluso con enlaces simbólicos y zips trucados. Las descargas son solo HTTPS, con huella obligatoria y tope de tamaño; el destino se comprueba al conectar para que no apunte a tu equipo ni a tu red local (SSRF). |
| Alguien que se queda con una sesión de la dueña del equipo (un equipo desatendido, una cookie robada) | Quitar cuentas o cambiar ajustes del equipo | Cada cuenta puede activar la **verificación en dos pasos** (TOTP con códigos de recuperación), y la dueña del equipo puede exigirla. Quitar otra cuenta, cambiar la credencial de Google, actualizar, permitir crear cuentas desde fuera y dejar de exigir la verificación en dos pasos **piden otra vez la contraseña de quien actúa** y, si tiene 2FA, un código. Cambiar la contraseña, activar o quitar el 2FA propio también las piden. Nadie puede cambiar la contraseña ni el 2FA de otra cuenta. |
| Un desconocido que llega a la página | Registrarse solo y mirar o tocar lo tuyo, llenar el panel de cuentas, gastar la memoria de tu equipo, ejecutar algo en él, adivinar qué nombres existen, hacerse pasar por alguien con su correo | **Desde fuera del equipo no puede crear una cuenta**, y la página de entrada no lo ofrece, salvo que la dueña lo permita con su contraseña en Administración › Seguridad ([desde dónde se crean cuentas](#desde-dónde-se-crean-cuentas)). Si lo permite, quien llegue a la página puede crear la suya. **No ve los servidores de nadie**, pero **puede crear los suyos en tu equipo, sin topes**, aunque sin las opciones de plantilla que cambian el programa que se ejecuta ni elegir carpetas. Un servidor suyo admite plugins, que son programas ([lo que eso significa](#cada-cuenta-con-sus-servidores)). **No lo permitas si puede llegar gente que no conoces**; la dueña del equipo puede quitar una cuenta con sus servidores. Límite de 5 altas cada 15 minutos por dirección y 30 en total, y 20 cuentas nuevas en 24 horas; todas quedan en la auditoría. Al elegir un nombre cogido se sabe que existe (no se puede evitar), pero nada más. Una cuenta con correo se crea con un código que llega a esa dirección, así que es de quien lee ese buzón. Un nombre de usuario lo elige cualquiera: antes de compartirle algo, confirma que esa cuenta es de quien crees. |
| Alguien con quien compartiste un servidor | Hacer más de lo que le diste, o ver tus otros servidores | Al compartir eliges qué áreas ve, si solo mira o también lo usa y, aparte, **si puede instalar y cambiar archivos**. Los demás servidores no existen para esa cuenta: la misma respuesta que uno inventado. No puede compartirlo con nadie, borrarlo ni cambiar sus ajustes. Dar acceso a los archivos pide tu contraseña. Quitarlo corta al instante su consola abierta. **Quien puede cambiar archivos puede ejecutar cualquier programa con el usuario con el que corre Colmena** y, donde los juegos no van [confinados](#juegos-confinados-linux), leer la clave de sesión y la base de datos, y con ello todos los servidores: solo para gente de plena confianza. |
| Otra cuenta de tu mismo PC | Leer la clave de sesión o la base de datos, crear antes que tú la primera cuenta (esto sí puede, hasta que exista), cambiar el `.jar` de un servidor, ocupar el puerto con una página de entrada falsa | La carpeta de datos solo deja entrar a la cuenta que ejecuta Colmena, a SYSTEM y a los administradores del equipo (en Linux y macOS, solo a tu usuario y a root). Ver [La carpeta de datos](#la-carpeta-de-datos), con sus límites. En Windows, «Abrir Colmena» comprueba que quien escucha en el puerto es un Colmena de tu cuenta antes de abrir el navegador; si escribes la dirección a mano, no hay quien lo compruebe. |
| Un servidor de juego que se porta mal | Gastar toda la RAM o CPU, lanzar procesos sin fin, quedarse colgado, dejar procesos huérfanos | Límites de RAM, CPU y número de procesos por instancia y cierre de **todo** el árbol de procesos (ver [aislamiento](#qué-hace-y-qué-no-el-aislamiento)). |
| Un plugin o un mod malicioso | Leer la clave de sesión o la base de datos y hacerse con cualquier cuenta, tocar otra instancia o tus archivos | En **Linux**, cada juego corre [confinado a su carpeta](#juegos-confinados-linux), [con límites](#lo-que-el-confinamiento-no-cubre): ejecutando Colmena a mano, uno hostil puede escapar. En Windows y macOS, **nada**: puede lo mismo que tu usuario. |
| Un descuido tuyo | Contraseñas filtradas en el historial o en los registros | La contraseña nunca va como opción de línea de comandos. Los valores marcados como secretos no se devuelven por la API y se tapan en la consola y en el registro de auditoría. Las contraseñas se guardan con Argon2id. |

**La cookie de sesión y los puertos.** Un navegador no distingue puertos: la cookie de `http://127.0.0.1:8420` llega también a
cualquier otro programa que abras en `http://127.0.0.1:<otro puerto>`, y quien la reciba puede usar tu sesión. En un equipo con
otras cuentas, no abras direcciones locales que no conozcas mientras tengas Colmena abierta, y cierra sesión al terminar. Si
publicas el panel, dale un nombre para él solo. Con HTTPS la cookie lleva el prefijo `__Host-`: ningún otro subdominio puede
cambiártela por la suya.

Todo lo importante queda en un **registro de auditoría** que se conserva 90 días. La dueña del equipo ve lo del equipo (entradas,
cuentas, ajustes); lo que pasa en un servidor (comandos, archivos, copias) solo lo ve su dueño.

## Cada cuenta con sus servidores

Cada servidor es de quien lo creó. **La dueña de este equipo no ve tus servidores en Colmena, pero puede abrir sus archivos en
el disco. En Windows, un plugin instalado por otra persona también puede. Usa Colmena solo en equipos de gente de confianza.**

- **Ser la dueña del equipo** (la primera cuenta) es ver las cuentas (nombre, cuántos servidores tienen y cuánta RAM), quitarlas con sus
  servidores, y cambiar los ajustes y la versión de Colmena. No incluye ver un servidor ajeno, poner topes, ni cambiar la contraseña o el rol de otra cuenta
  desde el panel. Antes de actualizar se dice cuántos servidores de otras cuentas están encendidos, sin decir cuáles.
- **Quien controla el equipo controla Colmena.** Con acceso a él se puede cambiar la contraseña de cualquiera (`colmena init --reset`, con Colmena cerrada),
  leer la base de datos o copiar un mundo. Eso no lo impide ningún panel; Colmena solo promete no enseñarlo.
- **Lo que sí se nota desde otra cuenta:** que un puerto está ocupado (sin decir por quién) y el uso total del equipo.
- **No hay cuotas por cuenta.** Cualquiera que se registre puede crear los servidores que quiera y gastar la RAM, la CPU y el disco del equipo. El límite
  de RAM de cada servidor solo vale donde el sistema puede imponerlo ([aislamiento](#qué-hace-y-qué-no-el-aislamiento)).
- **Al actualizar desde una versión anterior**, la cuenta de administrador más antigua pasa a ser la dueña del equipo, los servidores que había pasan a ella y las demás
  conservan lo que ya podían hacer como servidores compartidos (también las otras administradoras). Un aviso te lleva a repasarlo, y queda una
  copia de la base de datos de antes, `colmena.db.antes-de-actualizar`: bórrala cuando compruebes que todo está bien.
  - Las cuentas que antes solo miraban o manejaban servidores ahora **pueden crear los suyos**, y con ellos ejecutar programas en el equipo. El
    aviso las nombra: quita las que no deban.
  - Si exigías la verificación en dos pasos a los administradores y había más de uno, desde ahora se exige a **todas** las cuentas: el rol que las
    distinguía ya no existe, y así ninguna se queda sin ella. Se cambia en Administración › Seguridad.

### Desde dónde se crean cuentas

- **Desde este mismo equipo**, sin código: el navegador o la ventana de Colmena abiertos en él, por `localhost` o `127.0.0.1`.
- **Desde la red, un túnel o un proxy, no**, ni con Google ni con correo, hasta que la dueña lo active. Quien ya tiene cuenta entra igual.
- **Un proxy o un túnel instalado en el mismo equipo no cuenta como «este equipo»** aunque la conexión salga de él (Caddy, nginx, `tailscale
  serve`, Cloudflare Tunnel): se nota por sus encabezados, por la dirección que pide o porque arrancaste con `--public-url` o `--trust-proxy`. Al
  ver el primero, Colmena deja de fiarse de las conexiones locales hasta que se reinicia, también de la tuya: actívalo entonces en Administración.
- **Lo que no se puede distinguir:** un túnel que solo reenvía la conexión, sin encabezados, usado por alguien que finge pedir `localhost` antes de
  que nadie más pase por él. Si publicas así el panel, arranca con `--public-url`: con eso queda cerrado desde el principio.
- **Un programa de este equipo** (también un plugin sin [confinar](#juegos-confinados-linux)) puede crear una cuenta: ya podía ejecutar cosas en él.

## Actualizar desde el panel en Linux

El servicio de Colmena no puede escribir su programa ni nada del sistema, y sigue así. Lo cambia `colmena-update.service`, que es root y por eso
**no acepta nada de fuera**:

- El panel solo crea un archivo vacío, `/run/colmena/actualizar`. `colmena-update.path` lo ve y enciende la unidad, que lo borra **sin leerlo**. No hay
  forma de decirle qué versión, de dónde ni con qué orden.
- La unidad pregunta por su cuenta a GitHub y solo instala una versión **más nueva** que la que hay, con la firma correcta para ese número. La
  descarga queda en `/var/lib/colmena-update`, donde solo escribe root. Para la vuelta atrás usa el paquete, igual de firmado, de la versión instalada.
- Root no abre nada en la carpeta de datos, que es de la cuenta `colmena`: la copia de la base de datos y la prueba de que la nueva arranca se hacen con
  esa cuenta. Lo único que lee de ella es la versión que dice estar en marcha, sin seguir enlaces y sin pasar de 64 letras.
- **Qué lograría quien se hiciera con el servicio de Colmena:** adelantar la instalación de la última versión firmada, con su reinicio, o fingir que una
  versión rota funciona. Un juego [confinado](#juegos-confinados-linux) ni siquiera puede pedirla; sin confinar, sí.
- **Lo que no cambia:** quien tenga la clave con la que se firman las versiones puede instalar lo que quiera en tu equipo, igual que con
  `sudo colmena update`.
- Se quita con `sudo systemctl disable --now colmena-update.path`.

Antes de instalar queda una copia de la base de datos, `colmena.db.antes-de-instalar`, solo legible por Colmena. Se pisa en la siguiente.

## Qué NO hace Colmena

Conviene tenerlo claro para no confiarse de más:

- **No cifra el tráfico si no se lo pides.** Escucha en HTTP. En `127.0.0.1` no hace falta; si lo abres a la red, tu
  contraseña viaja en claro por ella. Para cifrar, usa `--https` ([HTTPS propio](INSTALACION.md#https-propio)), un proxy con
  HTTPS, una VPN o un túnel SSH. No la expongas directamente a Internet, tampoco con `--https`.
- **El certificado de `--https` no lo avala nadie.** Cifra, pero el navegador no puede saber que es el tuyo: la primera vez,
  compara la huella con la que Colmena enseñó al arrancar. Si aceptas sin mirar, alguien de tu red podría haberse puesto en medio. No
  sirve para firmar otros sitios aunque roben su clave. Lleva dentro el nombre y las direcciones de tu equipo, que ve quien se conecte.
- **No te protege de quien puede crear servidores o cambiar sus archivos.** Un plugin, un mod o un guion son programas, así que esa
  persona puede ejecutar cualquiera en este equipo (con el usuario de Colmena) y, con ello, llegar a lo de las demás cuentas. En Linux,
  con los [juegos confinados](#juegos-confinados-linux) y el servicio, le cuesta mucho más (a mano y con tu usuario de escritorio,
  [puede salirse](#lo-que-el-confinamiento-no-cubre)), pero no lo tomes como permiso para repartirlo.
- **Compartir sin el permiso de archivos no es una barrera perfecta:** si un plugin ya instalado deja descargar o ejecutar cosas desde
  la consola del juego, quien escriba en ella podrá usarlo. Quitar el permiso no deshace lo que ya instaló.
- **No te protege de una plantilla maliciosa que tú mismo instales.** Una plantilla decide qué programa se lanza. Las
  plantillas oficiales vienen dentro de Colmena; las de terceros (la carpeta `templates/` de tus datos) instálalas solo si
  confías en su autor, y lee su `start` y sus pasos de `install` antes.
- **No aísla los juegos como lo hace un contenedor o una máquina virtual.** Mira la sección siguiente.
- **No garantiza que el binario que descargas sea el que publicó el equipo.** Comparar la huella con
  `SHA256SUMS` detecta descargas dañadas o alteradas en el camino, pero ese archivo viene del mismo sitio que
  el binario. Cada archivo publicado lleva además una procedencia firmada por GitHub
  ([cómo comprobarla](INSTALACION.md#comprobar-que-la-descarga-es-auténtica)): demuestra que salió de este repositorio, no que el código sea bueno, y no
  sirve si alguien se hace con la cuenta que publica. `colmena update` sí exige la **firma** de quien mantiene el proyecto
  ([qué cubre y qué no](FIRMA.md#de-qué-protege-y-de-qué-no)). La primera instalación sigue dependiendo de lo anterior. Los ejecutables y el instalador todavía **no van firmados** para Windows (por eso SmartScreen avisa).
- **Los secretos de plantilla no están cifrados en disco.** Se ocultan en la interfaz, en la consola y en el registro,
  pero el valor vive en la base de datos de Colmena y, si la plantilla lo escribe en un archivo de configuración, también
  en ese archivo. Protege la carpeta de datos como protegerías una contraseña.
- **Las direcciones de los avisos (webhooks) sí van cifradas**, con una clave derivada de `session.key`: quien se lleve solo `colmena.db` no puede escribir en tu canal de Discord. Las que guardó una versión anterior se cifran al arrancar y sus restos se quitan del archivo; no alcanza a las copias de `colmena.db` que hicieras antes. Si alguna salió de tu equipo, crea otro webhook en Discord y borra el viejo.
- **El bot de Discord es opcional y, salvo que elijas el compartido, es tuyo.** Solo conecta hacia Discord, no abre puertos, no pide permisos en tu servidor de Discord ni lee mensajes. Su token lo pone la dueña del equipo, se guarda cifrado con `session.key` y no vuelve al navegador ni sale en el registro. Cada persona une su Discord con un código de un solo uso pedido desde su sesión, y desde Discord puede lo mismo que desde la web, con la misma regla y el segundo factor exigido. Quien controle su cuenta de Discord puede usar ese vínculo sin tu contraseña ni código: quítalo en «Mi cuenta» (cambiar la contraseña también lo quita). Discord ve las órdenes y las respuestas, con los nombres de servidores y jugadores. En el portal de Discord puedes desactivar «Public Bot» para que nadie más lo añada.
- **El bot de Discord compartido exige confiar en quien lleva la central.** Está oculto si no hay una central fijada (por la dueña del equipo o por quien compiló) y apagado hasta que la dueña lo elige. Quien la lleva, o entre en su equipo, **ve los nombres de servidores y jugadores y sus direcciones** en las respuestas, y **puede encender, apagar o reiniciar en nombre de quien se una**; no puede actuar por quien no se unió ni llegar a la consola, los archivos o la administración. Colmena llama hacia fuera por `wss://`, solo mientras hay alguien vinculado o un código pendiente, y no manda nada hasta que la central demuestra tener la clave pública fijada. Se identifica con una clave propia, distinta para cada central y guardada cifrada con `session.key`: quien copie la carpeta de datos se lleva también esa identidad. Cambiar de central empieza sin vínculos. Desvincularse o cambiar la contraseña vale al momento en tu equipo, aunque la central no conteste. Detalle: [BOT-COMPARTIDO.md](BOT-COMPARTIDO.md).
- **Panel y avisos de Discord.** Lo que dice un botón (`custom_id`) no es de fiar: se valida entero y en cada pulsación se vuelve a aplicar la regla de la API a la cuenta de quien pulsa. `/panel` solo lo ve quien lo pide. **Fijar** un panel es publicar en ese canal los servidores que ves, su estado, cuántos hay dentro y su dirección (también las de fuera, si llevas la entrada): no salen nombres de jugadores, pide confirmación y deja de mostrarse si desvinculas tu Discord; pero lo ya escrito sigue en el canal hasta que alguien pulse un botón o borres el mensaje. Los avisos por mensaje directo están apagados hasta que cada persona los activa, los permisos se miran al mandarlos y hay un límite de ritmo. Discord ve su contenido, con nombres de servidores y jugadores.
- **Los avisos en el teléfono salen de tu equipo**, solo si alguien los activa. Van cifrados para ese navegador, y firmados con una clave
  propia de tu Colmena. El servicio que los lleva (Apple, Google, Mozilla o Microsoft) ve la dirección de tu casa, cuándo se mandan y a qué
  dispositivo, pero no de qué son. Cada uno solo le llega a quien puede ver aquello de lo que avisa en ese momento. Colmena únicamente escribe a esos servicios, nunca a tu red, diga lo que diga el navegador. La clave y las
  direcciones se guardan cifradas con `session.key`. Un teléfono perdido los sigue recibiendo hasta que cambies tu contraseña.
- **No se actualiza sola.** El panel avisa; instalar lo pide la dueña del equipo desde el panel, con su contraseña, o quien tiene acceso al equipo, con `colmena update`. Falla cerrado: sin clave
  pública dentro del programa, sin firma, con la firma de otra versión, con otra huella o si la nueva no arranca, no cambia nada. Quien
  controle la página de versiones puede esconderte que hay una nueva, pero no colarte otra.
- **Las copias en la nube no quitan todos los secretos de tus juegos.** Van cifradas y antes se quitan los archivos de claves y
  se vacían las contraseñas que se reconocen en los archivos de ajustes, pero un plugin puede guardar las suyas en una base
  de datos o en un archivo con otra forma. Quien tenga la clave de recuperación y entre en tu Drive las abre. Sin la clave no hay
  quien las recupere: apúntala fuera de este equipo. Restaurar una copia de la nube trae programas (plugins, mods): tráelas
  solo de tu propio Drive.
- **Cada cuenta tiene su nube.** Su permiso de Drive y su clave no los usa ni los ve otra cuenta, tampoco la dueña del equipo; la
  excepción es un servidor que compartes, cuyas copias van a tu Drive. Ambos están cifrados con `session.key`: quien administra
  el equipo puede abrir sus archivos en el disco. Quitar una cuenta borra su permiso y su clave; lo subido sigue en su Drive.
- **Sincronizar un servidor entre tus equipos sí sube sus contraseñas.** Al revés que las copias en la nube, viaja entero: archivos sin
  limpiar y variables secretas, para que funcione igual en el otro equipo. Va cifrado con tu clave de recuperación (contenido y nombres);
  Google ve tamaños y horas. Está apagado hasta que lo activas en cada servidor. Quien tenga tu Drive **y** tu clave se lleva el servidor con
  sus claves, y en cada equipo donde lo uses quedan en el disco. Lo que llega se comprueba entero antes de colocarlo, pero trae programas
  (plugins, mods): son los de tu otro equipo. Las tablas que Colmena guarda para comparar (nombres de archivos y ajustes, con las variables secretas) van
  cifradas en el disco con `session.key`, no entran en ninguna copia y se borran al dejar de sincronizar, al quitar el servidor o la cuenta.
  Mientras se sube un punto, esos ajustes pasan sin cifrar por un archivo temporal (`sync/tmp`) que solo puede leer la cuenta de Colmena; se borra al
  terminar y, tras un corte, al volver a abrir. Solo queda a la vista si Colmena avisó de que no pudo proteger la carpeta de datos. Las variables que cambian qué programa se ejecuta solo se aceptan si la cuenta es la dueña del equipo.
- **El turno entre equipos evita molestias, no es una garantía.** Drive no tiene cerrojos: sin Internet, o si Google tarda en enseñar un archivo,
  dos equipos pueden tenerlo encendido a la vez. Lo que protege tu mundo es que nada se sobrescribe: al volver a verse, uno de los dos queda como copia aparte.
- **No hace copias de seguridad de tu carpeta de datos por sí sola** (sí tiene copias de las instancias; mira la
  interfaz). Guarda también `colmena.db`.
- **Lo que presta un amigo no es de fiar, y Colmena lo trata así.** Prestar servidores viene apagado y solo lo enciende la dueña del
  equipo. Va cifrado y firmado, y los programas que trae esperan a que los apruebes, pero los paquetes de datos y los ajustes de los
  plugins entran sin preguntar. Qué cubre y qué no: [PRESTAR.md](PRESTAR.md).

## Minecraft

- **El EULA lo aceptas tú.** Sin marcarlo no se crea el servidor, no se descarga nada y no se escribe `eula.txt`. La auditoría
  guarda quién lo aceptó.
- **Solo fuentes conocidas.** Los servidores y Java se descargan de sus sitios oficiales, de una lista cerrada de direcciones, y con
  la huella que publica cada uno (ver [ARQUITECTURA.md](ARQUITECTURA.md#fuentes-de-minecraft-y-java)).
- **Log4Shell (CVE-2021-44228).** En Vanilla, Fabric y Quilt anteriores a 1.18.1 Colmena aplica las protecciones que publicó Mojang.
  Los demás dependen de su propia compilación. Aun así, una versión antigua acumula otros fallos: no la abras a Internet.
- **`online-mode=false`** deja entrar con el nombre de cualquiera, también de un operador. La comprobación previa lo avisa.
- **Plugins y mods son programas** y hacen lo mismo que el usuario con que corre el servidor; en Linux, solo [dentro de su carpeta](#juegos-confinados-linux) y con toda la red. Instala solo los de confianza.
- **De dónde salen.** De Modrinth, Hangar o CurseForge, solo por HTTPS, de los servidores de archivos de cada tienda y comprobando la huella que publica. Eso
  garantiza que llega lo que hay en la tienda, **no que sea inofensivo**. Quien tiene permiso de archivos puede instalar y subir plugins y mods: equivale a dejarle ejecutar
  programas en este equipo con tu usuario. Dárselo pide tu contraseña.
- **Los jar se miran sin ejecutarlos**, con topes de tamaño y de memoria, para saber de quién son, qué necesitan y si son para otro servidor.
- **Los modpacks son de desconocidos.** Antes de instalar uno se ve qué trae. Se rechaza entero si tiene rutas que salen de la carpeta, descargas de
  sitios no permitidos (solo `cdn.modrinth.com`, `github.com`, `raw.githubusercontent.com` y `gitlab.com`, y en los de CurseForge, sus servidores) o archivos sin huella. No puede
  poner operadores, lista blanca ni vetos, ni cambiar el servidor, su puerto, RCON o la comprobación de cuentas. **Sus guiones y programas no se instalan** salvo los
  que confirmes tras leerlos, y Colmena no los ejecuta nunca. Los paquetes de servidor sueltos (`.zip`) y los jar que un pack trae dentro no tienen huella con la que compararlos, y la de lo que baja de GitHub o GitLab la pone el propio pack: la vista previa dice cuántos hay y de qué repositorios.
- **La clave de CurseForge** es tuya: se guarda cifrada con una clave derivada de `session.key`, solo viaja a `api.curseforge.com` y no se devuelve ni se anota.
- **Deshacer un cambio** devuelve los jar, no lo que un plugin ya hiciera con su configuración o con el mundo.
- **Los mundos subidos son de desconocidos.** Se extraen aparte, sin enlaces, con topes de tamaño y de número de archivos, y no se colocan si no traen un `level.dat` válido. Eso no los hace inofensivos: un mundo puede llevar **bloques de comandos y paquetes de
  datos**, que dan órdenes dentro del juego (no en tu equipo). Solo su dueño sube, sustituye o reinicia mundos, siempre con el servidor apagado y una copia antes; quien tiene permiso de archivos puede bajarlos y poner paquetes de datos. Un mundo lleva dentro datos de quienes jugaron.
- **Las cabezas de los jugadores salen de Mojang, así que sus nombres salen de tu equipo.** Para enseñar la skin real, Colmena (no tu navegador) manda cada nombre a `api.mojang.com`, pide el perfil a `sessionserver.mojang.com` y la imagen a `textures.minecraft.net`: Mojang ve la dirección de tu casa, qué nombres y cuándo. Viene encendido; la dueña del equipo lo apaga en Administración › Conexiones y entonces no sale ningún nombre. Solo por HTTPS a esos tres sitios, sin seguir redirecciones, con topes de tamaño, medidas y tiempo, un límite de consultas y lo recibido vuelto a dibujar antes de enseñarlo. En un servidor con `online-mode=false`, el nombre puede ser de otra persona en Mojang y saldrá su skin.
- **La comprobación previa no llama a nadie** para saber tu dirección pública.
- **`server.properties` guarda claves** (RCON, servicio de administración). Quien solo mira no puede leer ni descargar
  archivos de estas instancias (`403`): los plugins guardan sus claves en sus propios archivos (el token de un bot, la contraseña de una base de datos, el secreto de un proxy), y solo los abren su dueño y las personas a las que dio la parte Archivos y algo más que mirar. Sí ve la lista de archivos.
- Las **opciones avanzadas de Java** son una lista cerrada de formas: no admiten agentes, rutas, archivos de opciones ni órdenes.

## Portería, túnel y relay

- **Un desconocido no llega al servidor.** La portería lee el saludo y el nombre, y solo une con el juego a las parejas de nombre y dirección aprobadas. A los demás les contesta lo mismo a todos: no se sabe si un nombre existe,
  está aprobado desde otro sitio o fue rechazado. Lo que venga colado en la dirección (identidades de BungeeCord) se quita.
- **La dirección es el control, y tiene límites.** Quien comparta la conexión de un amigo (su casa o, con CG-NAT, parte de su operador) comparte su dirección; en IPv6 se aprueba la red `/64`. Con `online-mode=true` además hace falta
  la cuenta de Minecraft. **Con `online-mode=false` el nombre se falsifica** y la dirección es lo único que queda.
- **Lo que no cubre:** los puertos que abran los plugins (mapas web, voz, Geyser), y los programas de este mismo equipo, que alcanzan el puerto interno.
- **No uses `ban-ip`** con portería o túnel: el juego ve a todos como `127.0.0.1`, salvo con la IP real encendida.
- **IP real (opcional, solo con la portería y Paper, Purpur o Folia):** el juego se cree la dirección que le digan en su puerto interno. Por eso ese puerto escucha solo en `127.0.0.1` y Colmena no la enciende sin portería: nadie de la red puede inventarla.
  **Los programas de este mismo equipo sí**, incluidos los plugins de otro servidor. Con ella, los plugins del servidor conocen las direcciones de tus jugadores y pueden guardarlas o enviarlas; quien solo mira las sigue viendo recortadas en la consola.
- **Límites por servidor:** 100 conexiones (30 reservadas a conocidos), 8 por dirección, 8 segundos por paquete inicial y 30 solicitudes pendientes. Frenan abusos; **no paran un DDoS** que llene la conexión.
- **El relay es de confianza.** Le dice a Colmena de dónde viene cada jugador: quien lo administre puede fingir la dirección de un amigo aprobado y, con `online-mode=false`, entrar como él. También ve nombres, direcciones y, en ese modo, la
  partida sin cifrar. Usa uno tuyo ([RELAY.md](RELAY.md)).
- **Cupos del relay:** 40 conexiones por cuenta y 6 por dirección, con un 30 % reservado a direcciones que ya jugaron. Hace falta más que un puñado de direcciones para dejar fuera a tus amigos, pero **no para un ataque grande**.
- **La conexión con el relay** es TLS 1.3 con su clave fijada desde el emparejamiento. El código sirve una vez y vence; la credencial se guarda cifrada en Colmena y como huella en el relay.
- **Las invitaciones** no aprueban a nadie: solo marcan la solicitud.
- **Quién ve qué:** quien solo mira recibe las direcciones de los jugadores recortadas, también en la consola (en vivo y en el historial) y en los archivos de texto que pueda leer. Se guardan 90 días como máximo.

## La carpeta de datos

Dentro están las cuentas, la clave de sesión y los programas de tus servidores. Cada vez que arranca,
Colmena comprueba que nadie más pueda entrar y, si hace falta, lo corrige:

- **Windows:** le pone una lista de permisos propia, sin heredar los de la carpeta de fuera, con control total para la
  cuenta que ejecuta Colmena, `SYSTEM` y `Administradores` (así siguen funcionando el antivirus y las copias de Windows).
  Vale para todo lo que hay dentro, salvo un archivo al que alguien le puso permisos a mano. Antes de darla por buena prueba a crear, leer y borrar un archivo; si no puede, deja los
  permisos de antes. No cambia el propietario.
- **Linux y macOS:** modo `0700` para la carpeta y `0600` para `session.key`, `colmena.db` y `colmena-https.key`, si son de tu usuario.

Puedes verlo con `icacls "C:\ruta\de\datos"` o `ls -ld`.

**Cuando no puede, arranca igual y avisa** en el registro (con el motivo) y a la dueña del equipo en la página principal:
«La carpeta de datos no se pudo proteger: no la dejes en un equipo con otras cuentas». Pasa si:

- el disco no guarda permisos (**FAT32 o exFAT**, lo normal en pendrives), es extraíble o es una **unidad de red**;
- la carpeta tiene cosas que no son de Colmena, o es la raíz de un disco: cerrarla dejaría a otras cuentas sin lo suyo. En ese
  caso solo se cierran `session.key`, `colmena.db` y `colmena-https.key`, **no** los archivos de los servidores;
- la carpeta es de otra cuenta, o está reservada para otra.

Lo que esto **no** cubre:

- **`colmena.exe` en la versión portable.** Colmena protege `datos\`, no la carpeta donde descomprimiste el programa. Si
  otra cuenta puede escribir ahí, puede cambiar `colmena.exe` por otro (o apartar `datos\` y dejar otra carpeta suya, que
  Colmena usaría con el aviso de arriba). Por eso la portable debe ir dentro de tu carpeta de
  usuario ([INSTALACION.md](INSTALACION.md#versión-portable-windows)).
- Un **administrador** del equipo (o root): puede leerlo todo.
- Las **copias de seguridad** que mandes a una carpeta elegida por ti: usan los permisos de esa carpeta.
- Si pones la **carpeta de los servidores** en un sitio donde otra cuenta puede escribir (por ejemplo, la raíz de `D:\`), Colmena cierra la
  suya, pero un disco compartido sigue siendo menos seguro que tu carpeta de usuario. Solo la dueña del equipo elige carpetas, y solo para sus servidores; las
  rutas de red se rechazan sin tocarlas, para no mandar tus credenciales de Windows a otro equipo.
- Lo que alguien hubiera leído o cambiado **antes** de que se cerrara. Si tuviste los datos a la vista en un PC compartido,
  cambia las contraseñas y, con Colmena parada, borra `session.key`: crea otra y se cierran todas las sesiones. Con ella se
  cifran la verificación en dos pasos, las claves de CurseForge y las direcciones de los avisos (webhooks), así que tendrás que volver a escribirlas y activar otra vez los avisos en cada teléfono,
  y a quien tuviera la verificación en dos pasos hay que quitársela antes con `colmena init --reset --disable-2fa`.

## Qué hace y qué no el aislamiento

«Aislamiento» aquí significa: cómo se lanza cada servidor de juego y qué puede tocar. Hoy es distinto en cada sistema.

| | Windows | Linux |
|---|---|---|
| Qué agrupa el servidor | Un **Job Object** de Windows por instancia | Un **grupo de procesos** y, si el sistema lo permite, un **cgroup v2** por instancia |
| Límite de RAM | Sí (límite de memoria del Job) | Sí, si hay cgroups v2 delegados (`memory.max`) |
| Límite de CPU | Sí (tope duro en % del equipo) | Sí, si hay cgroups v2 delegados (`cpu.max`) |
| Tope de procesos (para uno que los lanza sin fin) | Sí: 512 por instancia | Sí, si hay cgroups v2 delegados: 4096 por instancia, contando hilos (`pids.max`) |
| Cerrar el árbol entero de procesos | Sí. Si Colmena muere, Windows cierra el Job y con él al juego | Sí (grupo de procesos + cgroup). Si Colmena muere, el juego recibe `SIGKILL` |
| Parada limpia (Ctrl+C) | Sí, con un pequeño ayudante que envía Ctrl+C a la consola del juego | Sí, señal de interrupción |
| Detecta cuelgues por falta de memoria | Sí | Sí (OOM del cgroup) |
| Con qué **usuario** corre el juego | **El tuyo** (el que ejecutó Colmena) | El usuario de sistema **`colmena`** (sin shell, sin contraseña) si usas el servicio; el tuyo si lo ejecutas a mano. **El mismo para todas las instancias** |
| Qué archivos puede leer o cambiar | **Todos los que puedas tú**: documentos, claves, otras instancias | **Confinado: solo su carpeta**, y leer los programas y la configuración del sistema ([detalle](#juegos-confinados-linux)). Sin confinar: con el servicio, todo `/var/lib/colmena`, incluidas las claves de Colmena y las otras instancias; a mano, todo lo que puedas tú |
| Aislamiento de red | No: puede conectarse a donde quiera y escuchar en cualquier puerto | No (aunque la unidad systemd evita escaladas de privilegios) |
| Elevación de privilegios | Hereda lo que tenga tu usuario (si abres Colmena como administrador, el juego también) | `NoNewPrivileges`, sin capacidades, sin acceso a `sudo`/setuid, sin discos ni otros dispositivos y sin ver los procesos de otros usuarios |

En pocas palabras:

- **Windows** es una **cinta de seguridad contra accidentes**, no un muro: protege tu PC de un juego que se desboca
  (memoria, CPU, procesos que no mueren), pero un juego malicioso podría leer o borrar tus archivos como si fuera tú.
  **No ejecutes Colmena como administrador en Windows**, y úsala solo con servidores de juegos y plantillas en los que
  confíes.
- **Linux con el servicio** añade un **recinto**: el juego corre con un usuario sin privilegios y la unidad systemd le
  quita casi todo lo que no necesita. Dentro de él, cada juego va confinado a su carpeta. Sigue sin haber contenedores:
  un juego malicioso puede usar la red y no está a prueba de fallos del núcleo.
- **macOS** (experimental) solo agrupa los procesos para cerrarlos juntos: **no limita RAM ni CPU** y, si Colmena muere de
  golpe, el juego puede seguir vivo. Colmena lo avisa en cada instancia. Corre con tu usuario, como en Windows.
- Un **usuario por instancia** en Linux es una meta pendiente (ver [ARQUITECTURA.md](ARQUITECTURA.md#pendiente-explícito)).
  **Hoy todas las instancias comparten el usuario `colmena`**; las separa el confinamiento. Si necesitas aislamiento fuerte entre juegos que no se fían entre sí, usa una
  máquina virtual o un contenedor por cada uno, o una instalación de Colmena por grupo de confianza.

### Juegos confinados (Linux)

Antes de convertirse en el juego, el proceso renuncia a casi todos los archivos del equipo con **Landlock**, del propio núcleo
de Linux. No hace falta ser root ni instalar nada, no tiene vuelta atrás y alcanza a todo lo que el juego lance. También a los
instaladores de Forge y NeoForge.

| | |
|---|---|
| Leer y escribir | Su carpeta. Su temporal y su «casa» (`HOME`) también están dentro, en `.colmena/juego` |
| Solo leer y ejecutar | `/usr`, `/etc`, `/lib*`, `/bin`, `/sbin`, `/proc`, `/sys`, la carpeta de su Java y el DNS del equipo |
| Nada | La carpeta de datos (`session.key`, `colmena.db`, copias), las demás instancias, `/home`, `/tmp`, `/opt`, `/var`, los discos montados y la clave de `--tls-key`, aunque esté en `/etc` |

Tampoco puede leer la memoria ni el entorno de Colmena y, desde Linux 6.12, ni mandarle señales ni conectarse a los sockets Unix
abstractos (sin ruta en disco) de programas de fuera. La red sigue abierta.

**Qué núcleo hace falta.** Linux 6.2 o posterior (Ubuntu 24.04, Debian 13). Con 5.19 a 6.1 (Debian 12) funciona, con un aviso: un
plugin podría vaciar un archivo de Colmena sin leerlo. Con uno más viejo, como el 5.15 de Ubuntu 22.04, o con Landlock apagado, **el
juego arranca sin confinar y Colmena lo avisa** en su consola, en su página y en *Administración → Seguridad*.

**Exigirlo.** En *Administración → Seguridad*, «No encender ningún juego que no quede confinado» prefiere un servidor apagado a uno
sin confinar. Está apagado por defecto; quitarlo pide tu contraseña.

**Si un juego deja de funcionar:**

- **Un mundo en otro disco con un enlace simbólico** ya no se abre; Colmena avisa al encender. Mueve ahí los archivos o monta esa
  carpeta dentro de la instancia: `sudo mount --bind /mnt/disco/mundo /var/lib/colmena/instances/<id>/world`.
- **Una plantilla propia que guardaba en `HOME`** estrena una casa vacía: copia lo suyo a `.colmena/juego/casa`. Esa carpeta y el
  temporal **no entran en las copias**, y el temporal se vacía en cada encendido.
- **Último recurso:** `--no-confine` al arrancar Colmena (`COLMENA_ARGS=--no-confine` con el servicio) los deja a todos como antes.
- Si dentro de la carpeta hay **otro nombre de un archivo secreto de Colmena** (un enlace duro que dejó un plugin antes de esta
  versión), el juego no enciende y dice cuál es. Cambia tus contraseñas: pudo leerlo.

#### Lo que el confinamiento no cubre

- **Sockets Unix con ruta.** Landlock no filtra `connect()` a un socket que sea un archivo, aunque esté en una carpeta que el
  juego no puede abrir: basta con que los permisos normales del sistema dejen a su usuario. **Si ejecutas Colmena a mano con tu
  usuario de escritorio, un plugin hostil puede salirse del confinamiento**: con `systemd-run --user` o `tmux` lanza programas
  sin confinar, con `ssh-agent` usa tus claves SSH y con Docker (si tu usuario puede usarlo) controla el equipo. **Con el
  servicio systemd el riesgo es mucho menor**, porque el usuario `colmena` no tiene sesión, agente ni grupo `docker`; no es
  nulo, porque los sockets del sistema abiertos a cualquier usuario siguen a su alcance. No metas `colmena` en `docker` ni en
  otros grupos.
- **`chmod`, `chown` y fechas (`utime`).** Landlock no los controla. Con el mismo usuario, un juego malicioso no puede leer así un
  archivo de Colmena, pero sí cambiarle los permisos o las fechas y dejarla sin arrancar.
- **La red**, también la de este mismo equipo.
- **Separar usuarios.** Todos los juegos siguen siendo el mismo usuario del sistema.
- **Lo de antes.** No deshace lo que un plugin ya hubiera leído, ni cubre los enlaces duros que dejara entre dos instancias.

## Buenas prácticas

1. Mantén Colmena en `127.0.0.1` y llega por un túnel SSH o una VPN. Si usas un proxy, que sea con HTTPS; si lo abres a tu red, `--https`.
2. Crea contraseñas largas y únicas (mínimo 10 caracteres). Al compartir un servidor, da solo las partes que hagan falta, y
   «Instalar contenido y cambiar archivos» solo a quien confiarías el equipo entero.
3. No ejecutes Colmena como administrador (Windows) ni como `root` (Linux).
4. Instala solo plantillas que entiendas. Una plantilla con `download` sin una huella SHA-256 que tú verificaste es una
   puerta abierta.
5. Mantén el equipo, Colmena y los servidores de los juegos al día. Revisa el registro de auditoría de vez en cuando.
6. Haz copias de tu carpeta de datos y guarda `session.key` y `colmena.db` como lo que son: material sensible.
