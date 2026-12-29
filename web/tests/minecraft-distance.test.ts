import { describe, expect, it } from 'vitest';
import { lowDistance } from '#lib/minecraft/create.ts';

describe('distancia al crear', () => {
	const d = (ram_mb: number) => ({ kind: 'mods' as const, max_players: 10, ram_mb });
	it('deja la estándar si alcanza', () => expect(lowDistance(d(4096))).toBeNull());
	it('baja a 8 si falta un poco', () => expect(lowDistance(d(3072))).toBe(8));
	it('baja a 6 si falta mucho', () => expect(lowDistance(d(2048))).toBe(6));
});
