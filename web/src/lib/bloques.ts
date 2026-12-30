/** Bloques que sabe dibujar la interfaz: textura de arriba y de los lados (ver art.svelte.ts). Solo las que hay en static/arte/pp. */
export const BLOQUES = {
	cesped: ['grass_block_top', 'grass_block_side'],
	diamante: ['diamond_ore', 'diamond_ore'],
	oro: ['gold_ore', 'gold_ore'],
	ladrillo: ['bricks', 'bricks'],
	tronco: ['oak_log', 'oak_log'],
	piedra: ['stone', 'stone']
} as const;
export type Bloque = keyof typeof BLOQUES;
