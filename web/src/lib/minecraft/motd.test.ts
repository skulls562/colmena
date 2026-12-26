import { describe, expect, it } from 'vitest';
import { parseMotd } from './motd';

describe('parseMotd', () => {
	it('separa colores, estilos y líneas', () => {
		expect(parseMotd('§aHola §lmundo\n§cfin§r ya\nsobra')).toEqual([
			[{ color: '#55ff55', text: 'Hola ' }, { color: '#55ff55', bold: true, text: 'mundo' }],
			[{ color: '#ff5555', text: 'fin' }, { text: ' ya' }]
		]);
	});
	it('no se rompe con un § suelto', () => {
		expect(parseMotd('a§')).toEqual([[{ text: 'a' }]]);
	});
});
