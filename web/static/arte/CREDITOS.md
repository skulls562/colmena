# Créditos del arte y las tipografías de la interfaz

| Qué | Origen | Licencia |
|---|---|---|
| Texturas de bloque (`pp/*.png`) | «Pixel-Perfection», de Hugh «XSSheep» Rutland y colaboradores (Toby109tt, tacotexmex, devurandom): https://github.com/minetest-texture-packs/Pixel-Perfection | **CC BY-SA 4.0** (`pp/LICENSE.txt`) |
| Portada del inicio (escena y rótulo «COLMENA») | Dibujo propio en el navegador sobre esas texturas (`web/src/lib/hero/`) | el código es MIT |
| Cubos de bloque de accesos, menú y servidores sin mapa (`web/src/lib/components/Block.svelte`) | Se dibujan en el navegador con esas texturas | el código es MIT; las texturas, CC BY-SA 4.0 |
| Iconos en cubo (cabeza, cofre, mesa, estantería) | Dibujo propio (`web/src/lib/iconos.ts`) sobre la textura de tablones. Con las originales descargadas, la cabeza de Steve, el cofre y la librería se recortan de ellas (`web/src/lib/reales.ts`, solo coordenadas) | el código es MIT; la textura libre, CC BY-SA 4.0; las originales son de Mojang y no van en el repositorio |
| Cabezas de los jugadores | La skin de cada uno, que el equipo pide a Mojang (se apaga en Administración); sin ella, dibujo propio a partir del nombre (`web/src/lib/sections.ts`) | las skins son de sus autores y no van en el repositorio; el dibujo es MIT |
| Jersey 15 (títulos y botones) | paquete npm `@fontsource/jersey-15` | SIL OFL 1.1 |
| Figtree (texto) | paquete npm `@fontsource-variable/figtree` | SIL OFL 1.1 |
| Geist Mono (datos) | paquete npm `@fontsource-variable/geist-mono` | SIL OFL 1.1 |
| Capturas del panel en la entrada (`../signin/*.webp`) | Capturas propias de Colmena con servidores de ejemplo | como el código, MIT |
| Iconos Phosphor | paquete npm `phosphor-svelte` | MIT |

Ojo: la licencia del arte **no es la MIT del código**. CC BY-SA 4.0 pide atribución y que las obras derivadas de estas
texturas se compartan con la misma licencia.

El repositorio y los ejecutables no llevan ninguna textura, logotipo ni arte de Mojang o Minecraft. La dueña del equipo puede
pedir que su propio servidor descargue las originales de Mojang para uso propio (apagado por defecto); se quedan en la
carpeta de datos.
