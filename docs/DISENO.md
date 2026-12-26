# Dirección visual: lanzador de juego

Encargo: que se sienta como el lanzador de Minecraft (captura de referencia del dueño), juvenil y muy fácil de usar.
Se toman **solo la composición y los colores**. **Prohibido** usar logotipos, texturas, arte, iconos o la fuente de
Mojang, Minecraft u otras marcas. Sin abejas (el nombre Colmena no se ilustra), sin mascotas ni aspecto infantil. Arte y
fuentes con licencia libre, guardados en el repo (ver `web/static/arte/CREDITOS.md`).

Recetas de Refero (se copian recetas, no identidad): IFTTT `5b6fe855-d622-4ed8-a989-5062996487dd` (tarjetas),
Lightdash `afd725f0-1182-48bc-be7a-7e643412f1a9` (trama diagonal, transiciones).

## Composición
- Barra lateral gris carbón (≥900 px): cuenta y salir arriba; Inicio; cada servidor como entrada rectangular (bloque,
  nombre, estado) con marca vertical en la activa; abajo Nueva instancia y Administración. En estrechas se colapsa a la
  barra inferior.
- Cabecera: nombre de la sección en pequeño y pestañas en línea (Instancias, Hoy) con subrayado verde; búsqueda a la derecha.
- Inicio: escena propia por capas (`web/src/lib/hero/`, siempre con las texturas libres) con el rótulo «COLMENA · by skulls»; franja con selector de servidor (izquierda), **botón grande
  Encender/Apagar** que monta sobre la imagen (centro) y estado más dirección con copiar (derecha); fila de tarjetas
  (Jugadores, Copias, Plugins y mods); debajo, todos los servidores (lista con sus botones, portadas o mapa) con una sola barra de búsqueda y filtros. Los medidores van dentro de cada servidor.
- Nueva instancia: cabecera con paisaje, pasos en casillas, fichas con un bloque por tipo.

## Color
Oscuro es el principal; el claro sigue al sistema y es sencillo (grises piedra, sin blanco puro). Valores en `web/src/app.css`.
| Rol | Oscuro | Claro |
|---|---|---|
| lienzo / lateral / cabecera / tarjeta / control | `#1a1918` `#2f2d2c` `#252322` `#2a2827` `#43403e` | `#dcdbd7` `#cbcac5` `#d3d2ce` `#e9e8e4` `#d8d7d2` |
| texto / secundario / tenue | `#f5f4f3` `#cbc8c5` `#aca8a5` | `#181716` `#383633` `#45433f` |
| verde de acción (texto blanco) | `#3a7f26` | `#3a7f26` |
| estados: listo, cambiando, fallo | `#ffc93c` `#54c8f2` `#ff6478` | `#7a4f00` `#54c8f2` `#b92339` |

## Tipografía
- Jersey 15 (peso 400): solo títulos y botones; nunca por debajo de 18 px.
- Figtree: todo lo demás (16 px base). Geist Mono: datos, registros, direcciones.

## Formas y componentes
- Cuadrado: radios de 2 a 4 px. Botones con borde oscuro y relieve (luz arriba, sombra abajo); al pulsar se hunden 2 px.
- Un selector nunca parece texto: desplegable con caja verde y flecha; opciones como fichas con casilla marcada; pocas
  opciones cortas (dificultad, modo) como riel segmentado.
- Opciones avanzadas: panel con borde amarillo, trama diagonal e icono; «Más opciones» es un botón con «+».
- Estado siempre con color **y** texto.

## Movimiento
150 ms en controles, 200 ms en tarjetas, `cubic-bezier(.4,0,.2,1)`. Con `prefers-reduced-motion` no se anima nada.

## Accesibilidad (AA)
Contraste 4,5:1 en texto y 3:1 en controles; foco visible de 2-3 px; objetivos de 44 px en táctil; arte decorativo sin
texto alternativo; sobre el paisaje el texto va siempre encima de un velo oscuro.

## Marca y arte
Bloque de césped + «Colmena» en Jersey 15; el mismo bloque es el icono de la PWA y de los instaladores
(`node web/scripts/make-icons.mjs`). El logotipo «Paja» de `assets/brand/` solo queda en la cabecera de los README.

Los bloques y paisajes se dibujan en el navegador (`web/src/lib/art.svelte.ts`) a partir de las texturas de 16×16 de
«Pixel-Perfection» (CC BY-SA 4.0). En el repositorio no entra nada de Mojang. Un administrador puede activar (apagado por
defecto, aceptando el EULA) que su servidor baje las originales: entonces mandan en bloques, cabeceras y mapas.

## Portadas
La de un servidor de Minecraft es el mapa cenital de su mundo. Sin mundo, un paisaje de bloques dibujado a partir del id.
