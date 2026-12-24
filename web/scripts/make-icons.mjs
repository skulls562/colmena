// Genera los iconos de Colmena a partir del símbolo «Paja» de assets/brand/ con el Edge o Chrome local
// (sin servicios externos): PNG de la PWA, copias de las variantes claras en static/marca/, apple-touch-icon, favicon.ico y assets/brand/colmena.ico.
// Uso: node scripts/make-icons.mjs   (desde web/; COLMENA_CHROME=ruta si el navegador no está en un sitio habitual)
import { execFileSync } from 'node:child_process';
import { copyFileSync, existsSync, mkdirSync, mkdtempSync, readFileSync, rmSync, writeFileSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { join, resolve } from 'node:path';

const MARCA = resolve(import.meta.dirname, '../../assets/brand');
const STATIC = resolve(import.meta.dirname, '../static');
const GRAFITO = '#1F1E1B';
const HUESO = '#EDE8DF';

const candidatos = [
	process.env.COLMENA_CHROME,
	'C:/Program Files (x86)/Microsoft/Edge/Application/msedge.exe',
	'C:/Program Files/Microsoft/Edge/Application/msedge.exe',
	'C:/Program Files/Google/Chrome/Application/chrome.exe',
	'/usr/bin/google-chrome',
	'/usr/bin/chromium'
].filter(Boolean);
const navegador = candidatos.find((c) => existsSync(c));
if (!navegador) throw new Error('No encuentro Edge ni Chrome; indica la ruta en COLMENA_CHROME.');

const simbolo = readFileSync(join(MARCA, 'colmena-simbolo.svg'), 'utf8').match(/ d="([^"]+)"/)[1];
const trabajo = mkdtempSync(join(tmpdir(), 'colmena-iconos-'));

/** Símbolo (viewBox 96) centrado en un cuadrado de 128 con la proporción dada. */
function sello(escala, relleno) {
	const t = 64 - 48 * escala;
	return `<path fill="${relleno}" transform="translate(${t} ${t}) scale(${escala})" d="${simbolo}"/>`;
}
const svg = (cuerpo) => `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 128 128">${cuerpo}</svg>`;

// Icono de aplicación: baldosa grafito de esquinas redondeadas con el símbolo en hueso.
const baldosa = svg(`<rect width="128" height="128" rx="29" fill="${GRAFITO}"/>${sello(0.9167, HUESO)}`);
// Maskable y apple-touch-icon: fondo a sangre (el sistema recorta) y símbolo dentro de la zona segura.
const sangre = svg(`<rect width="128" height="128" fill="${GRAFITO}"/>${sello(0.7, HUESO)}`);

function png(contenido, tam) {
	const html = join(trabajo, `i${tam}.html`);
	const salida = join(trabajo, `i${tam}-${Math.random().toString(36).slice(2)}.png`);
	writeFileSync(html, `<!doctype html><meta charset="utf-8"><style>html,body{margin:0;background:transparent}svg{display:block;width:${tam}px;height:${tam}px}</style>${contenido}`);
	execFileSync(navegador, ['--headless=new', '--disable-gpu', '--hide-scrollbars', '--default-background-color=00000000', `--window-size=${tam},${tam}`, `--screenshot=${salida}`, `file:///${html.replace(/\\/g, '/')}`], { stdio: 'ignore' });
	return readFileSync(salida);
}

/** ICO con PNG incrustados (válido desde Windows Vista). */
function ico(tamanos) {
	const imgs = tamanos.map((t) => png(baldosa, t));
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

try {
	writeFileSync(join(STATIC, 'icon.svg'), svgFavicon());
	// Variantes para fondo oscuro que usa la cabecera (Logo.svelte).
	mkdirSync(join(STATIC, 'marca'), { recursive: true });
	for (const n of ['horizontal-claro', 'favicon-claro', 'simbolo-claro']) copyFileSync(join(MARCA, `colmena-${n}.svg`), join(STATIC, 'marca', `colmena-${n}.svg`));
	writeFileSync(join(STATIC, 'icon-192.png'), png(baldosa, 192));
	writeFileSync(join(STATIC, 'icon-512.png'), png(baldosa, 512));
	writeFileSync(join(STATIC, 'icon-maskable-512.png'), png(sangre, 512));
	writeFileSync(join(STATIC, 'apple-touch-icon.png'), png(sangre, 180));
	writeFileSync(join(STATIC, 'favicon.ico'), ico([16, 32, 48]));
	const icoApp = ico([16, 24, 32, 48, 64, 128, 256]);
	writeFileSync(join(MARCA, 'colmena.ico'), icoApp);
	writeFileSync(join(MARCA, '../../packaging/windows/colmena.ico'), icoApp); // junto a los instaladores
	console.log('iconos listos');
} finally {
	rmSync(trabajo, { recursive: true, force: true });
}

/** Favicon SVG con el corte pequeño: grafito en pestañas claras, hueso en las oscuras. */
function svgFavicon() {
	const corte = readFileSync(join(MARCA, 'colmena-favicon.svg'), 'utf8').match(/ d="([^"]+)"/)[1];
	return `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 96 96"><style>path{fill:${GRAFITO}}@media (prefers-color-scheme:dark){path{fill:${HUESO}}}</style><path d="${corte}"/></svg>\n`;
}
