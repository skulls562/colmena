export interface Box {
	x: number;
	y: number;
	w: number;
	h: number;
}
export interface MapLayout {
	width: number;
	height: number;
	hub: Box;
	nodes: Box[];
	compact: boolean;
}

export const NODE_W = 188;
export const NODE_H = 58;
const HUB_W = 132;
const HUB_H = 44;
export const RING_MAX = 12;

/**
 * Coloca el equipo en el centro y las instancias en un anillo (ancho) o en una columna con
 * columna vertebral (estrecho). Determinista y sin dependencias para poder probarlo.
 */
export function layoutMap(n: number, width: number): MapLayout {
	// El anillo solo cabe con pocas instancias; con muchas (o en móvil) se usa la columna.
	if (width < 640 || n > RING_MAX) {
		const nodeW = Math.min(420, Math.max(160, width - 56));
		const hub: Box = { x: 0, y: 0, w: HUB_W, h: HUB_H };
		const nodes = Array.from({ length: n }, (_, i): Box => ({ x: 40, y: HUB_H + 28 + i * (NODE_H + 14), w: nodeW, h: NODE_H }));
		return { width, height: HUB_H + 28 + n * (NODE_H + 14), hub, nodes, compact: true };
	}
	const ry = Math.max(170, n * 15);
	const height = Math.round(ry * 2 + NODE_H + 70);
	const rx = Math.max(150, width / 2 - NODE_W / 2 - 24);
	const cx = width / 2;
	const cy = height / 2;
	const nodes = Array.from({ length: n }, (_, i): Box => {
		const a = -Math.PI / 2 + (2 * Math.PI * i) / Math.max(n, 1);
		return { x: Math.round(cx + rx * Math.cos(a) - NODE_W / 2), y: Math.round(cy + ry * Math.sin(a) - NODE_H / 2), w: NODE_W, h: NODE_H };
	});
	return { width, height, hub: { x: cx - HUB_W / 2, y: cy - HUB_H / 2, w: HUB_W, h: HUB_H }, nodes, compact: false };
}

/** Punto del borde de `b` más cercano al centro de `to`, para anclar las líneas finas. */
export function anchor(b: Box, to: Box): { x: number; y: number } {
	const cx = b.x + b.w / 2;
	const cy = b.y + b.h / 2;
	const tx = to.x + to.w / 2;
	const ty = to.y + to.h / 2;
	const dx = tx - cx;
	const dy = ty - cy;
	if (dx === 0 && dy === 0) return { x: cx, y: cy };
	const s = Math.min(dx !== 0 ? b.w / 2 / Math.abs(dx) : Infinity, dy !== 0 ? b.h / 2 / Math.abs(dy) : Infinity);
	return { x: cx + dx * s, y: cy + dy * s };
}
