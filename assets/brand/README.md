# Marca de Colmena

> Los iconos de la PWA y de los instaladores (`colmena-icono.svg`, `colmena.ico`) ya no son «Paja»: son el bloque de césped
> (CC BY-SA 4.0, ver `web/static/arte/CREDITOS.md`). Lo demás de esta carpeta es la marca anterior.

Identidad «Paja»: una colmena de paja cosida, anterior al hexágono. Rollos que se montan uno sobre otro, piquera descentrada. En el logotipo, la «o» de «colmena» tiene por ojo la puerta de la colmena.

## Colores
- Hueso `#EDE8DF` (sobre fondo oscuro) y grafito `#1F1E1B` (sobre fondo claro). Son neutros cálidos de marca; el acento de la interfaz y el ámbar «listo» no cambian.

## Archivos
| Archivo | Uso |
|---|---|
| `colmena-simbolo.svg` / `-claro` | Símbolo solo, desde unos 40 px. `-claro` es hueso, para fondo oscuro. |
| `colmena-favicon.svg` / `-claro` | Corte simplificado para tamaños de 16 a 32 px (pestañas, listas, cabecera). |
| `colmena-logotipo.svg` / `-claro` | Solo la palabra «colmena». |
| `colmena-horizontal.svg` / `-claro` | Símbolo + palabra; cabecera, README, documentos. |
| `colmena-una-tinta.svg` | Horizontal en un solo color (sellos, grabados, fax). Cámbiale el `fill` si hace falta. |
| `colmena-icono.svg` / `-claro` | Icono de aplicación (baldosa de esquinas redondeadas). |
| `colmena.ico` | Icono de Windows (16 a 256 px). Lo usan el acceso directo y el instalador. |

Los PNG de la PWA, `apple-touch-icon.png` y `favicon.ico` de la interfaz y el `colmena.ico` se regeneran desde `web/static/arte/cesped.png` con `node web/scripts/make-icons.mjs` (usa el Edge o Chrome local; no necesita servicios externos).

## Reglas de uso
- Deja alrededor del símbolo un margen igual a la altura de un rollo de paja (aprox. 1/6 del alto).
- No lo estires, no lo gires, no le cambies los colores fuera de hueso y grafito.
- No lo uses a menos de 16 px; entre 16 y 32 px usa el corte `favicon`.

## Tipografía y licencia
- Las letras del logotipo salen de **Young Serif** (SIL Open Font License 1.1), convertida a contornos y modificada. No se distribuye ningún archivo de fuente; la licencia está en `OFL-YoungSerif.txt`.
- Los dibujos del símbolo y del logotipo son parte de Colmena y van bajo la misma licencia MIT del repositorio.
- No se hizo búsqueda de marcas registradas ni de parecidos.
