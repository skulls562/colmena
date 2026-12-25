/** Bloques que sabe dibujar la interfaz: textura de arriba y de los lados (ver art.svelte.ts). */
export const BLOQUES = {
	cesped: ['grass_block_top', 'grass_block_side'],
	diamante: ['diamond_ore', 'diamond_ore'],
	oro: ['gold_ore', 'gold_ore'],
	lava: ['lava_still', 'lava_still'],
	esmeralda: ['emerald_ore', 'emerald_ore'],
	ladrillo: ['bricks', 'bricks'],
	tronco: ['oak_log_top', 'oak_log'],
	hielo: ['ice', 'ice'],
	piedra: ['stone', 'stone'],
	rubi: ['redstone_ore', 'redstone_ore']
} as const;
export type Bloque = keyof typeof BLOQUES;
