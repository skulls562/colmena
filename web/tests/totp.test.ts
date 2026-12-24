import jsQR from 'jsqr';
import { describe, expect, it } from 'vitest';
import { cleanCode, groupSecret, isRecoveryCode, isSecondFactor, isTotpCode, looksLikeSetupCode, normalizeSetupCode, qrMatrix, qrPath, recoveryFile } from '../src/lib/totp';

/** Pinta la matriz como imagen en escala de grises (con margen) para que un lector real la decodifique. */
function render(m: boolean[][], scale = 6, quiet = 4) {
	const n = m.length + quiet * 2;
	const w = n * scale;
	const data = new Uint8ClampedArray(w * w * 4).fill(255);
	m.forEach((row, y) =>
		row.forEach((dark, x) => {
			if (!dark) return;
			for (let dy = 0; dy < scale; dy++)
				for (let dx = 0; dx < scale; dx++) {
					const i = (((y + quiet) * scale + dy) * w + (x + quiet) * scale + dx) * 4;
					data[i] = data[i + 1] = data[i + 2] = 0;
				}
		})
	);
	return { data, width: w, height: w };
}

describe('código QR local', () => {
	const urls = [
		'otpauth://totp/Colmena:admin?secret=JBSWY3DPEHPK3PXP&issuer=Colmena',
		'otpauth://totp/Colmena:ana.lopez?secret=JBSWY3DPEHPK3PXPJBSWY3DPEHPK3PXP&issuer=Colmena&algorithm=SHA1&digits=6&period=30',
		'otpauth://totp/Colmena:usuario-con-ñ?secret=ABCDEFGHIJKLMNOP234567&issuer=Colmena'
	];
	for (const url of urls)
		it(`un lector real decodifica ${url.slice(0, 40)}...`, () => {
			const img = render(qrMatrix(url));
			expect(jsQR(img.data, img.width, img.height)?.data).toBe(url);
		});
	it('el trazado SVG cubre exactamente los módulos oscuros', () => {
		const m = qrMatrix(urls[0]);
		const { d, size } = qrPath(m);
		expect(size).toBe(m.length + 8);
		const cells = [...d.matchAll(/M(\d+) (\d+)h(\d+)v1h-\d+z/g)].reduce((s, x) => s + Number(x[3]), 0);
		expect(cells).toBe(m.flat().filter(Boolean).length);
	});
	it('la matriz es cuadrada y tiene los tres buscadores de las esquinas', () => {
		const m = qrMatrix('x');
		expect(m.every((r) => r.length === m.length)).toBe(true);
		const n = m.length;
		const finder = (r: number, c: number) => [0, 6].every((k) => m[r + k].slice(c, c + 7).every(Boolean)) && !m[r + 1][c + 1] && m[r + 3][c + 3];
		expect([finder(0, 0), finder(0, n - 7), finder(n - 7, 0)]).toEqual([true, true, true]);
	});
});

describe('códigos', () => {
	it('reconoce códigos de la aplicación y de recuperación', () => {
		expect(isTotpCode('123456')).toBe(true);
		expect(isTotpCode('123 456')).toBe(true);
		expect(isTotpCode('12345')).toBe(false);
		expect(isRecoveryCode('abcde-fgh23')).toBe(true);
		expect(isRecoveryCode('abcdefgh23')).toBe(true);
		expect(isRecoveryCode('abcde-fgh2')).toBe(false);
		expect(isSecondFactor('hola')).toBe(false);
		expect(cleanCode(' 123 456 ')).toBe('123456');
		expect(cleanCode(' ABCDE-FGH23 ')).toBe('abcde-fgh23');
	});
	it('agrupa la clave y arma el archivo de recuperación', () => {
		expect(groupSecret('JBSWY3DPEHPK3PXP')).toBe('JBSW Y3DP EHPK 3PXP');
		const f = recoveryFile('admin', ['abcde-fgh23', 'zzzzz-11111'], new Date('2026-12-23T10:00:00Z'));
		expect(f).toContain('admin');
		expect(f).toContain('2026-12-23');
		expect(f).toContain('abcde-fgh23\nzzzzz-11111');
	});
	it('el código inicial vale con o sin guiones y en minúsculas', () => {
		expect(normalizeSetupCode(' k7qm-2xpd-rt5a ')).toBe('K7QM2XPDRT5A');
		expect(looksLikeSetupCode('k7qm-2xpd-rt5a')).toBe(true);
		expect(looksLikeSetupCode('abc')).toBe(false);
	});
});
