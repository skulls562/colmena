# Dirección visual: lanzador de juego

Encargo: que se sienta como el lanzador de Minecraft (captura de referencia del dueño), juvenil y muy fácil de usar.
Se toman **solo la composición y los colores**. **Prohibido** usar logotipos, texturas, arte, iconos o la fuente de
Mojang, Minecraft u otras marcas. Las abejas son solo el sprite «Buzzy Bees» (web/static/bees), pequeñas y ligadas a lo que se hace: llevar, descargar, esperar; nada más de mascotas ni aspecto infantil. Arte y
fuentes con licencia libre, guardados en el repo (ver `web/static/arte/CREDITOS.md`).

Recetas de Refero (se copian recetas, no identidad): IFTTT `5b6fe855-d622-4ed8-a989-5062996487dd` (tarjetas),
Lightdash `afd725f0-1182-48bc-be7a-7e643412f1a9` (trama diagonal, transiciones).

## Composición
- Barra lateral gris carbón (≥900 px): cuenta y salir arriba; Inicio; cada servidor como entrada rectangular (bloque,
  nombre, estado) con marca vertical en la activa; abajo Nuevo servidor y Administración. En estrechas se colapsa a la
  barra inferior. Dentro de un servidor de Minecraft en el móvil hay una sola barra: la de sus secciones; «Más» abre una hoja
  pegada abajo (`<dialog>`: Esc, tocar fuera o «Cerrar», y el foco vuelve a «Más») con el resto, Inicio y Hoy. Las
  solicitudes de entrada están en *Jugadores*, con su aviso en esa pestaña.
- Cabecera: nombre de la sección en pequeño y pestañas en línea (Servidores, Hoy) con subrayado del acento; búsqueda a la derecha.
- Inicio: escena propia por capas (`web/src/lib/hero/`, siempre con las texturas libres) con el rótulo «COLMENA · by skulls»; franja con selector de servidor (izquierda), **botón grande
  Encender/Apagar** que monta sobre la imagen (centro) y estado más dirección con copiar (derecha); fila de tarjetas
  (Jugadores, Copias, Plugins y mods); debajo, todos los servidores (lista con sus botones y portadas) con una sola barra de búsqueda, filtros y el botón «Úsalo en el celular». Los medidores van dentro de cada servidor.
- Nuevo servidor: título, pasos en casillas y fichas con un icono por tipo. Sin servidores, un estado vacío con un botón.

Los cubos isométricos (`Block.svelte`, con proporciones de inventario y dibujados a la resolución de pantalla: cabeza, cofre,
estantería, mesa y bloques) marcan los accesos del inicio y las secciones generales del menú (Jugadores, Copias, Archivos).
Con las texturas originales activadas, Jugadores, Copias y Archivos muestran la cabeza de Steve, el cofre y la librería del juego (`reales.ts`).

## Color
Panel de abejas: oscuro (marrones de propóleo) es el principal; el claro (cera) sigue al sistema, sin blanco puro. Valores en
`web/src/app.css`.
| Rol | Oscuro | Claro |
|---|---|---|
| lienzo / lateral / cabecera / tarjeta / control | `#17120d` `#231c12` `#1e180f` `#241d14` `#3c3122` | `#efe5cf` `#e5d5b0` `#eadcbb` `#faf3e1` `#ecdfbf` |
| texto / secundario / tenue | `#fbf5e9` `#dbd0bb` `#b9ac93` | `#1f1707` `#433615` `#54461f` |
| acento de siempre, miel (letra oscura) | `#ffc23d` | `#ffbe33` de relleno, `#8a5a00` en anillos |
| miel, polen, cera, hoja, cielo, orquídea, arcilla | `#ffc23d` `#ff9f4a` `#f4dc9c` `#8bd05a` `#62c6ee` `#c9a2f7` `#ff8d82` | `#855400` `#a34a00` `#73590f` `#2f6b1b` `#155f86` `#6a3da6` `#a82a24` |

- El acento lo elige cada cuenta (miel, césped, agua, lava, amatista); los colores de estado no cambian. Lo elegido y lo destacado usan el acento
  (`--accent`, y `--accent-fill` + `--on-accent` de relleno); el verde queda solo para «encendido» o «va bien». El contraste
  de cada acento se prueba en `web/tests/movil-paleta.test.ts`.
- Cada sección tiene su color (hexágono y filete del panel). Nunca es el único aviso de un estado: va con su palabra.
- La celda (`--hex`) solo recorta la foto de la cuenta y los iconos de sección. No hay fondos con patrón.
- La entrada copia la disposición de Refero 9d91ab67 (alta de Marathon): columna estrecha con el formulario a la izquierda y, desde
  900 px, un bloque plano de miel con una captura real del panel (`web/static/signin/`, con datos de ejemplo).

## Tipografía
- Jersey 15 (peso 400): solo títulos y botones; nunca por debajo de 18 px.
- Figtree: todo lo demás (16 px base). Geist Mono: datos, registros, direcciones.

## Formas y componentes
- Cuadrado: radios de 4 a 8 px. Botones con borde oscuro y relieve (luz arriba, sombra abajo); al pulsar se hunden 2 px.
- Un selector nunca parece texto: desplegable con caja del acento y flecha; opciones como fichas con casilla marcada; pocas
  opciones cortas (dificultad, modo) como riel segmentado.
- Opciones avanzadas: panel con borde amarillo, trama diagonal e icono; «Más opciones» es un botón con «+».
- Estado siempre con color **y** texto.

## Mi cuenta y Administración
Cabecera compacta, menú de secciones (columna desde 1100 px; si no, fila de celdas) y paneles con su estado en una
palabra. Referencias de Refero: Linear «Connected accounts» `6faefb43-55c6-4c99-a36c-19b02bbea27c` (fila por servicio),
Amie ajustes `f0b6aa7b-aac2-4f91-89df-cc8c0d0b09ae` (menú lateral) y Bee `7ec275d0-6462-433f-a068-c4ce248ccf0f`.

### Qué se enseña en cada caso
Solo es lo que se ve: quién puede hacer qué lo decide el servidor. La lógica está en `web/src/lib/visibility.ts`.

| Caso | Qué se ve | Qué no |
|---|---|---|
| Dueña del equipo | «Administración»; en Google y Drive sin credencial, enlace para ponerla; órdenes para HTTPS de los avisos; redes locales en los avisos a Discord | |
| Otra cuenta | Una línea: «lo hace la dueña del equipo» (Google, Drive, HTTPS) | Administración, órdenes del equipo, redes locales |
| Google vinculado | Con qué correo y «Desvincular»; sin credencial, una línea de que ahora no sirve para entrar | «Vincular» |
| Google sin vincular, con credencial | «Vincular»; una línea según el navegador esté en el equipo (se elige la cuenta) o no (código) | |
| Google sin vincular, sin credencial | Una línea; la dueña, con enlace | «Vincular» |
| Contraseña | Siempre (todas las cuentas tienen una); el formulario solo al pedirlo | |
| Correo comprobado y con envío | «La recuperas en la entrada con un código» | la orden de la terminal |
| Correo comprobado sin envío, sin comprobar, o usuario sin correo | Por qué no, y `colmena init --reset` (la dueña) o pedirlo a quien tiene el equipo | recuperación por correo |
| Nube (cada cuenta, la suya) | Drive, y la clave y las copias cuando pueden servir | nada de otras cuentas |
| Servidor compartido sin nube de su dueño | Que su dueño tiene que conectar Drive | subir |
| Sin credencial ni Drive ni clave | Una línea (la dueña, con enlace) | clave y copias |
| Sin Drive conectado o sin clave | Una línea: conecta y crea la clave para ver las copias | la lista de copias |
| Con Drive y clave | «Tus servidores en la nube»: «Usar en este equipo» si no está aquí, «Abrir» si está | «Borrar de la nube» si alguien lo usa |
| Servidor sincronizado en otro equipo | «Ya está funcionando en otro equipo»; a su dueño, en cuál | «Tomar el control» |
| Sincronizado y el otro sin señales (más de 5 min) | A su dueño, «Tomar el control», con la hora del último punto | |
| Sincronizado y sin conexión | A su dueño, «Encender sin conexión», si el turno no era de aquí | «Tomar el control» |
| Dos pasos activados | «Códigos nuevos» y «Desactivar»; se pide el código al cambiar contraseña, Google o Drive | |
| Dos pasos desactivados | «Activar» | campos de código |
| Dos pasos exigidos y sin activar | Abre en «Seguridad»; una línea en nube y avisos a Discord | nube, bot de Discord y avisos a Discord |
| Bot de Discord (en «Conexiones») | La dueña pone el token e invita el bot; en «Mi cuenta», cada cuenta pide código `/vincular` o desvincula (si no hay bot, solo avisa) | token guardado |
| Cabezas de jugadores (en «Conexiones») | La dueña activa o apaga consultar skins a Mojang; en «Jugadores» se ve la skin o la cabeza dibujada | el ajuste para otras cuentas |

## Movimiento
150 ms en controles, 200 ms en tarjetas, `cubic-bezier(.4,0,.2,1)`. Con `prefers-reduced-motion` no se anima nada.

## Accesibilidad (AA)
Contraste 4,5:1 en texto y 3:1 en controles; foco visible de 2-3 px; objetivos de 44 px en táctil; arte decorativo sin
texto alternativo; sobre la escena del inicio el texto va siempre encima de un velo oscuro.

## Marca y arte
En la interfaz, la colmena del icono + «Colmena» en Jersey 15. El icono de la app, la PWA, los instaladores y los README es la
colmena de cubos (dibujo propio, `node web/scripts/make-icons.mjs`).

La escena del inicio se dibuja en el navegador (`web/src/lib/art.svelte.ts`) a partir de las texturas de 16×16 de
«Pixel-Perfection» (CC BY-SA 4.0). En el repositorio no entra nada de Mojang. La dueña del equipo puede activar (apagado por
defecto, aceptando el EULA) que su equipo baje las originales: entonces las puede usar la interfaz.

## Portadas
Un color plano (sale del id, para distinguir servidores) con el icono Phosphor de su tipo: cubo (Minecraft), matraz (prueba) o
discos (los demás). Si el servidor tiene imagen propia (*Decorar servidor*), se ve esa. Sin arte de juego ni paisajes.
