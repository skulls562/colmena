/** Orden de versiones de Minecraft: `1.21.9` < `26.3` (desde 2026 el primer número es el año). Los sufijos (`-rc1`) se ignoran. */
export function compareMc(a: string, b: string): number {
	const parts = (v: string) => v.split('-')[0].split('.').map((x) => Number.parseInt(x, 10) || 0);
	const [x, y] = [parts(a), parts(b)];
	for (let i = 0; i < Math.max(x.length, y.length); i++) {
		const d = (x[i] ?? 0) - (y[i] ?? 0);
		if (d) return d;
	}
	return 0;
}
/** ¿Es un número de versión de verdad (no `latest` ni vacío)? */
export const isMcVersion = (v: string | undefined): v is string => !!v && /^\d+(\.\d+)+/.test(v);
