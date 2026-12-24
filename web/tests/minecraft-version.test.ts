import { describe, expect, it } from 'vitest';
import { compareMc, isMcVersion } from '../src/lib/minecraft/version';

describe('versiones de Minecraft', () => {
	it('ordena por números, no por texto, y 26.x es posterior a 1.21.x', () => {
		expect(compareMc('1.21.9', '1.21.10')).toBeLessThan(0);
		expect(compareMc('1.21.11', '1.21.9')).toBeGreaterThan(0);
		expect(compareMc('26.3', '1.21.11')).toBeGreaterThan(0);
		expect(compareMc('1.21', '1.21.0')).toBe(0);
		expect(compareMc('1.21.5-rc1', '1.21.5')).toBe(0);
	});
	it('reconoce un número de versión de verdad', () => {
		expect(isMcVersion('26.3')).toBe(true);
		expect(isMcVersion('latest')).toBe(false);
		expect(isMcVersion('')).toBe(false);
		expect(isMcVersion(undefined)).toBe(false);
	});
});
