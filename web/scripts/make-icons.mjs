// Genera los iconos de Colmena (PWA, favicon, app e instaladores) a partir del dibujo propio de píxeles de aquí abajo: una
// colmena de cubos de madera con su piquera, miel y una abeja. Sin navegador ni dependencias.
// Uso: node scripts/make-icons.mjs [--vista=archivo.png]   (desde web/). Después, en cmd/colmena-app:
//   go run github.com/tc-hib/go-winres@v0.3.3 make --arch amd64
import { writeFileSync } from 'node:fs';
import { join, resolve } from 'node:path';
import { deflateSync, crc32 } from 'node:zlib';

const MARCA = resolve(import.meta.dirname, '../../assets/brand');
const STATIC = resolve(import.meta.dirname, '../static');
const GRAFITO = '#1F1E1B';

const C = {
	k: '#3B230F', // contorno
	t: '#F2C66B', // tapa, luz
	T: '#D89B3F', // tapa
	l: '#E0A948', // madera clara
	m: '#B9772A', // madera
	d: '#7E4A19', // juntas
	s: '#8F5A20', // cara en sombra
	S: '#5E3512', // junta en sombra
	h: '#FFC21E', // miel
	H: '#FFE58A', // brillo de la miel
	n: '#1C1108', // piquera
	y: '#FFD028', // abeja
	b: '#2A1A0A', // rayas
	w: '#EAF6FF', // ala
	a: '#A9CBE6' // ala en sombra
};

// ---- Dibujo grande, 32×32 ----

function grande() {
	const g = Array.from({ length: 32 }, () => Array(32).fill('.'));
	const rect = (x0, y0, x1, y1, c) => {
		for (let y = y0; y <= y1; y++) for (let x = x0; x <= x1; x++) g[y][x] = c;
	};
	const caja = (x0, y0, x1, y1, c) => {
		rect(x0, y0, x1, y1, 'k');
		rect(x0 + 1, y0 + 1, x1 - 1, y1 - 1, c);
	};
	// Cuerpo: tablas apiladas, con la cara derecha en sombra.
	caja(3, 9, 28, 31, 'l');
	for (let y = 10; y <= 30; y++) {
		const tabla = (y - 10) % 5;
		for (let x = 4; x <= 27; x++) {
			const sombra = x >= 23;
			let c = tabla === 4 ? 'd' : tabla >= 2 ? 'm' : 'l';
			if (sombra) c = tabla === 4 ? 'S' : tabla >= 2 ? 's' : 'm';
			if (tabla === 1 && (x * 7 + y) % 11 < 2) c = sombra ? 's' : 'm'; // veta
			if (tabla === 3 && (x * 5 + y) % 13 < 2) c = sombra ? 'S' : 'd';
			g[y][x] = c;
		}
	}
	// Tejado en dos escalones.
	caja(6, 1, 25, 5, 'T');
	rect(7, 2, 24, 2, 't');
	caja(1, 4, 30, 10, 'T');
	rect(2, 5, 29, 6, 't');
	rect(2, 9, 29, 9, 'd');
	for (const x of [8, 16, 24]) rect(x, 7, x, 8, 'd');
	// Piquera en arco, con su repisa.
	rect(11, 22, 20, 30, 'k');
	rect(13, 20, 18, 21, 'k');
	rect(12, 23, 19, 30, 'n');
	rect(13, 21, 18, 22, 'n');
	rect(9, 29, 22, 30, 't');
	rect(9, 31, 22, 31, 'k');
	// Miel que escurre del tejado.
	rect(5, 10, 13, 12, 'h');
	rect(5, 13, 7, 17, 'h');
	rect(10, 13, 11, 15, 'h');
	rect(6, 18, 6, 18, 'h');
	rect(6, 10, 9, 10, 'H');
	rect(5, 13, 5, 15, 'H');
	// Abeja, con contorno para separarla de la madera.
	const abeja = [
		'....kkk.....',
		'...kwwwk....',
		'...kwwwak...',
		'....kwwak...',
		'..kkkkkkkk..',
		'.kyybbyybyyk',
		'kyyybbyybyby',
		'kyyybbyybyyk',
		'.kyybbyybyk.',
		'..kkkkkkkk..'
	];
	abeja.forEach((fila, y) => {
		[...fila].forEach((c, x) => {
			if (c !== '.') g[12 + y][20 + x] = c;
		});
	});
	g[18][31] = 'k';
	return g;
}

// ---- Dibujo pequeño, 16×16: a 16 px cada celda es un píxel ----

const PEQUENO = [
	'...kkkkkkkkkk...',
	'...kttttttttk...',
	'kkkkkkkkkkkkkkkk',
	'kttttttttttttttk',
	'kTTTTTTTTTTTTTTk',
	'.kkkkkkkkkkkkkk.',
	'.khhhhhllkkkkkk.',
	'.khhddddkwwkwwk.',
	'.khlllllkkkkkkkk',
	'.kmmmmmkyybyybyk',
	'.kddddddkybyybk.',
	'.kllllkkkkkkkks.',
	'.kmmmkknnnnkkss.',
	'.kddddknnnnkSSS.',
	'.kllttnnnnnnttm.',
	'.kkkkkkkkkkkkkk.'
].map((f) => [...f]);

const DIBUJOS = { grande: grande(), pequeno: PEQUENO };
for (const [nombre, g] of Object.entries(DIBUJOS)) {
	if (g.some((f) => f.length !== g.length || f.some((c) => c !== '.' && !C[c]))) throw new Error(`dibujo ${nombre} mal formado`);
}
const dibujo = (tam) => (tam <= 24 ? DIBUJOS.pequeno : DIBUJOS.grande);

// ---- Salidas ----

const rgb = (hex) => [1, 3, 5].map((i) => parseInt(hex.slice(i, i + 2), 16));

/** Lienzo RGBA de tam×tam con el dibujo centrado a `lado` px, sobre `fondo(x, y)` si lo hay. */
function lienzo(tam, lado = tam, fondo = null) {
	const g = dibujo(tam);
	const n = g.length;
	const margen = (tam - lado) / 2;
	const buf = Buffer.alloc(tam * tam * 4);
	const M = 8; // muestras por lado: bordes limpios cuando la escala no es entera
	for (let y = 0; y < tam; y++) {
		for (let x = 0; x < tam; x++) {
			const suma = [0, 0, 0];
			let cubierto = 0;
			for (let j = 0; j < M; j++) {
				for (let i = 0; i < M; i++) {
					const px = x + (i + 0.5) / M;
					const py = y + (j + 0.5) / M;
					const cx = Math.floor(((px - margen) * n) / lado);
					const cy = Math.floor(((py - margen) * n) / lado);
					let color = g[cy]?.[cx];
					color = color && color !== '.' ? C[color] : fondo?.(px, py, tam);
					if (!color) continue;
					rgb(color).forEach((v, k) => (suma[k] += v));
					cubierto++;
				}
			}
			if (!cubierto) continue;
			const o = (y * tam + x) * 4;
			suma.forEach((v, k) => (buf[o + k] = Math.round(v / cubierto)));
			buf[o + 3] = Math.round((255 * cubierto) / (M * M));
		}
	}
	return buf;
}

const sangre = () => GRAFITO;
const baldosa = (x, y, tam) => {
	const r = tam * 0.1875;
	const dx = Math.max(r - x, x - (tam - r), 0);
	const dy = Math.max(r - y, y - (tam - r), 0);
	return dx * dx + dy * dy <= r * r ? GRAFITO : null;
};

function png(ancho, alto, pixeles) {
	const trozo = (tipo, datos) => {
		const cuerpo = Buffer.concat([Buffer.from(tipo), datos]);
		const out = Buffer.alloc(cuerpo.length + 8);
		out.writeUInt32BE(datos.length, 0);
		cuerpo.copy(out, 4);
		out.writeUInt32BE(crc32(cuerpo), cuerpo.length + 4);
		return out;
	};
	const cab = Buffer.alloc(13);
	cab.writeUInt32BE(ancho, 0);
	cab.writeUInt32BE(alto, 4);
	cab.set([8, 6, 0, 0, 0], 8);
	const filas = Buffer.alloc((ancho * 4 + 1) * alto);
	for (let y = 0; y < alto; y++) pixeles.copy(filas, y * (ancho * 4 + 1) + 1, y * ancho * 4, (y + 1) * ancho * 4);
	return Buffer.concat([Buffer.from('89504e470d0a1a0a', 'hex'), trozo('IHDR', cab), trozo('IDAT', deflateSync(filas, { level: 9 })), trozo('IEND', Buffer.alloc(0))]);
}

const cuadrado = (tam, lado, fondo) => png(tam, tam, lienzo(tam, lado, fondo));

/** ICO con PNG incrustados (válido desde Windows Vista). */
function ico(tamanos) {
	const imgs = tamanos.map((t) => cuadrado(t));
	const cab = Buffer.alloc(6 + 16 * imgs.length);
	cab.writeUInt16LE(1, 2);
	cab.writeUInt16LE(imgs.length, 4);
	let pos = cab.length;
	imgs.forEach((img, i) => {
		const o = 6 + 16 * i;
		cab[o] = tamanos[i] >= 256 ? 0 : tamanos[i];
		cab[o + 1] = cab[o];
		cab.writeUInt16LE(1, o + 4);
		cab.writeUInt16LE(32, o + 6);
		cab.writeUInt32LE(img.length, o + 8);
		cab.writeUInt32LE(pos, o + 12);
		pos += img.length;
	});
	return Buffer.concat([cab, ...imgs]);
}

/** Los píxeles del dibujo grande como rectángulos SVG, uno por tramo del mismo color. */
function rects() {
	let out = '';
	DIBUJOS.grande.forEach((fila, y) => {
		for (let x = 0; x < fila.length; ) {
			let fin = x + 1;
			while (fila[fin] === fila[x]) fin++;
			if (fila[x] !== '.') out += `<rect x="${x}" y="${y}" width="${fin - x}" height="1" fill="${C[fila[x]]}"/>`;
			x = fin;
		}
	});
	return out;
}
const svg = (caja, cuerpo) => `<svg xmlns="http://www.w3.org/2000/svg" viewBox="${caja}" shape-rendering="crispEdges">${cuerpo}</svg>\n`;

writeFileSync(join(STATIC, 'icon.svg'), svg('0 0 32 32', rects()));
writeFileSync(join(MARCA, 'colmena-icono.svg'), svg('0 0 40 40', `<rect width="40" height="40" rx="7.5" fill="${GRAFITO}" shape-rendering="geometricPrecision"/><g transform="translate(4 4)">${rects()}</g>`)); // paquetes .deb y .rpm
writeFileSync(join(STATIC, 'icon-192.png'), cuadrado(192, 160, baldosa));
writeFileSync(join(STATIC, 'icon-512.png'), cuadrado(512, 416, baldosa));
writeFileSync(join(STATIC, 'icon-maskable-512.png'), cuadrado(512, 320, sangre)); // dentro de la zona segura
writeFileSync(join(STATIC, 'apple-touch-icon.png'), cuadrado(180, 128, sangre));
writeFileSync(join(STATIC, 'favicon.ico'), ico([16, 32, 48]));
const icoApp = ico([16, 24, 32, 48, 64, 128, 256]);
writeFileSync(join(MARCA, 'colmena.ico'), icoApp);
writeFileSync(join(MARCA, '../../packaging/windows/colmena.ico'), icoApp); // junto a los instaladores

// Vista previa: 256, 32 y 16 px sobre fondo claro y oscuro.
const vista = process.argv.find((a) => a.startsWith('--vista='))?.slice(8);
if (vista) {
	const ancho = 384;
	const alto = 576;
	const hoja = Buffer.alloc(ancho * alto * 4);
	for (const [fila, fondo] of [[0, '#E9E7E2'], [1, '#1A1918']]) {
		const base = fila * (alto / 2);
		for (let i = base * ancho; i < (base + alto / 2) * ancho; i++) hoja.set([...rgb(fondo), 255], i * 4);
		for (const [tam, x0, y0] of [[256, 16, 16], [32, 300, 16], [16, 300, 64]]) {
			const img = lienzo(tam);
			for (let y = 0; y < tam; y++) {
				for (let x = 0; x < tam; x++) {
					const o = (y * tam + x) * 4;
					const d = ((base + y0 + y) * ancho + x0 + x) * 4;
					const a = img[o + 3] / 255;
					for (let k = 0; k < 3; k++) hoja[d + k] = Math.round(img[o + k] * a + hoja[d + k] * (1 - a));
				}
			}
		}
	}
	writeFileSync(resolve(vista), png(ancho, alto, hoja));
}
console.log('iconos listos');
