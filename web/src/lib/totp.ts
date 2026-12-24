import qrcode from 'qrcode-generator';

/** Matriz de módulos del QR (true = oscuro). Se genera en el navegador: el secreto no sale a ningún servicio. */
// Los datos van en UTF-8: por defecto la librería solo codifica bien ASCII.
qrcode.stringToBytes = (text: string) => Array.from(new TextEncoder().encode(text));

export function qrMatrix(text: string): boolean[][] {
	const qr = qrcode(0, 'M'); // versión automática, corrección media
	qr.addData(text, 'Byte');
	qr.make();
	const n = qr.getModuleCount();
	return Array.from({ length: n }, (_, r) => Array.from({ length: n }, (_, c) => qr.isDark(r, c)));
}

/** Trazado SVG (un solo `path`) de la matriz, con 4 módulos de margen. Devuelve también el tamaño en módulos. */
export function qrPath(m: boolean[][], quiet = 4): { d: string; size: number } {
	const parts: string[] = [];
	m.forEach((row, y) => {
		let x = 0;
		while (x < row.length) {
			if (!row[x]) {
				x++;
				continue;
			}
			let w = 1;
			while (x + w < row.length && row[x + w]) w++;
			parts.push(`M${x + quiet} ${y + quiet}h${w}v1h-${w}z`);
			x += w;
		}
	});
	return { d: parts.join(''), size: m.length + quiet * 2 };
}

/** Secreto en grupos de 4 para leerlo o teclearlo: «JBSW Y3DP EHPK 3PXP». */
export const groupSecret = (s: string) => s.replace(/\s+/g, '').replace(/(.{4})/g, '$1 ').trim();

/** Texto para descargar los códigos de recuperación. */
export function recoveryFile(username: string, codes: readonly string[], when = new Date()): string {
	return [
		`Códigos de recuperación de Colmena para ${username}`,
		`Generados el ${when.toISOString().slice(0, 10)}`,
		'',
		'Cada código vale una sola vez. Guárdalos en un lugar seguro (no en este equipo).',
		'',
		...codes,
		''
	].join('\n');
}

/** Un código de la aplicación: 6 cifras (se ignoran espacios). */
export const isTotpCode = (s: string) => /^\d{6}$/.test(s.replace(/\s+/g, ''));
/** Un código de recuperación: «abcde-fgh23» (se acepta con o sin guion). */
export const isRecoveryCode = (s: string) => /^[a-z0-9]{5}-?[a-z0-9]{5}$/i.test(s.trim());
export const isSecondFactor = (s: string) => isTotpCode(s) || isRecoveryCode(s);
export const cleanCode = (s: string) => (isTotpCode(s) ? s.replace(/\s+/g, '') : s.trim().toLowerCase());

/** Código de configuración inicial: se acepta con o sin guiones y en minúsculas; el servidor lo normaliza igual. */
export const normalizeSetupCode = (s: string) => s.replace(/[\s-]+/g, '').toUpperCase();
export const looksLikeSetupCode = (s: string) => normalizeSetupCode(s).length >= 8;
