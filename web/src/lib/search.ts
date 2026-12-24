export interface SearchOptions {
	caseSensitive: boolean;
	regex: boolean;
}
export interface Range {
	start: number;
	end: number;
}
export interface Matcher {
	/** Sin consulta: coincide con todo y no resalta nada. */
	empty: boolean;
	error: 'invalid' | 'unsafe' | 'too-long' | null;
	test(text: string): boolean;
	ranges(text: string): Range[];
}

export const MAX_PATTERN = 200;
/** Las líneas se recortan antes de evaluar la regex para acotar el coste. */
export const MAX_SCAN = 2000;

const NOOP: Matcher = { empty: true, error: null, test: () => true, ranges: () => [] };

/**
 * Heurística contra backtracking catastrófico: cuantificador sobre un grupo que ya
 * contiene un cuantificador, p. ej. (a+)+ o (.*)* o (a|b*)+.
 */
export function isUnsafePattern(p: string): boolean {
	return /\((?:[^()\\]|\\.)*?(?:[+*]|\{\d+,\d*\})(?:[^()\\]|\\.)*?\)\s*(?:[+*]|\{\d+,\d*\})/.test(p);
}

function escapeRegex(s: string): string {
	return s.replace(/[.*+?^${}()|[\]\\]/g, '\\$&');
}

/** Crea un buscador. Nunca lanza: los patrones inválidos o peligrosos devuelven `error` y no coinciden con nada. */
export function createMatcher(query: string, opts: SearchOptions): Matcher {
	if (query === '') return NOOP;
	const failed = (error: Matcher['error']): Matcher => ({ empty: false, error, test: () => false, ranges: () => [] });
	if (query.length > MAX_PATTERN) return failed('too-long');
	if (opts.regex && isUnsafePattern(query)) return failed('unsafe');
	let re: RegExp;
	try {
		re = new RegExp(opts.regex ? query : escapeRegex(query), opts.caseSensitive ? 'g' : 'gi');
	} catch {
		return failed('invalid');
	}
	const ranges = (text: string): Range[] => {
		const out: Range[] = [];
		const s = text.length > MAX_SCAN ? text.slice(0, MAX_SCAN) : text;
		re.lastIndex = 0;
		let m: RegExpExecArray | null;
		while ((m = re.exec(s)) !== null) {
			if (m[0] === '') {
				re.lastIndex++; // evita bucle infinito con coincidencias vacías
				continue;
			}
			out.push({ start: m.index, end: m.index + m[0].length });
			if (out.length >= 50) break;
		}
		return out;
	};
	return { empty: false, error: null, test: (t) => ranges(t).length > 0, ranges };
}

/** Parte un texto en trozos resaltados / normales para pintarlo sin innerHTML. */
export function splitByRanges(text: string, ranges: Range[]): { text: string; hit: boolean }[] {
	if (!ranges.length) return [{ text, hit: false }];
	const parts: { text: string; hit: boolean }[] = [];
	let pos = 0;
	for (const r of ranges) {
		if (r.start > pos) parts.push({ text: text.slice(pos, r.start), hit: false });
		parts.push({ text: text.slice(r.start, r.end), hit: true });
		pos = r.end;
	}
	if (pos < text.length) parts.push({ text: text.slice(pos), hit: false });
	return parts;
}
