// Cuentas de las gráficas con el tiempo como eje: los tramos sin muestras quedan como huecos.

export interface ChartPoint {
	t: number;
	v: number;
}

/** Parte las muestras donde pasa más de `gap` ms sin ninguna. Sin `gap`, todo es un solo tramo. */
export function segments<P extends ChartPoint>(points: P[], gap?: number): P[][] {
	const out: P[][] = [];
	for (const p of points) {
		const cur = out[out.length - 1];
		if (cur && (gap === undefined || p.t - cur[cur.length - 1].t <= gap)) cur.push(p);
		else out.push([p]);
	}
	return out;
}

/** Índice de la muestra más cercana a ese instante. */
export function nearest(points: ChartPoint[], t: number): number {
	let best = 0;
	for (let i = 1; i < points.length; i++) if (Math.abs(points[i].t - t) < Math.abs(points[best].t - t)) best = i;
	return best;
}
