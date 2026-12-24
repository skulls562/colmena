import type { Template, TemplateVariable } from './types';

export type VariableError =
	| { key: 'required' }
	| { key: 'int' }
	| { key: 'min'; n: number }
	| { key: 'max'; n: number }
	| { key: 'minLen'; n: number }
	| { key: 'maxLen'; n: number }
	| { key: 'pattern' }
	| { key: 'option' };

/** Valores iniciales de una plantilla: el `default` de cada variable (o vacío del tipo correcto). */
export function defaultsFor(t: Pick<Template, 'variables'>): Record<string, unknown> {
	const out: Record<string, unknown> = {};
	for (const v of t.variables) {
		if (v.default !== undefined && v.default !== null) out[v.key] = v.default;
		else out[v.key] = v.type === 'bool' ? false : v.type === 'int' ? '' : '';
	}
	return out;
}

const isEmpty = (x: unknown) => x === undefined || x === null || x === '';

/**
 * Valida un valor según el tipo y los límites de la plantilla (la API vuelve a validar;
 * esto solo evita ida y vuelta). Devuelve null si está bien.
 */
export function validateVariable(v: TemplateVariable, value: unknown): VariableError | null {
	if (v.type === 'bool') return null;
	if (isEmpty(value)) return v.required ? { key: 'required' } : null;
	if (v.type === 'int') {
		const n = typeof value === 'number' ? value : Number(value);
		if (!Number.isInteger(n)) return { key: 'int' };
		if (v.min !== undefined && n < v.min) return { key: 'min', n: v.min };
		if (v.max !== undefined && v.max > 0 && n > v.max) return { key: 'max', n: v.max };
		return null;
	}
	const s = String(value);
	if (v.type === 'enum') return v.options?.includes(s) ? null : { key: 'option' };
	// string y secret: min/max son longitudes.
	if (v.min !== undefined && v.min > 0 && s.length < v.min) return { key: 'minLen', n: v.min };
	if (v.max !== undefined && v.max > 0 && s.length > v.max) return { key: 'maxLen', n: v.max };
	if (v.pattern) {
		try {
			if (!new RegExp(v.pattern).test(s)) return { key: 'pattern' };
		} catch {
			// patrón inválido en la plantilla: lo decide el servidor
		}
	}
	return null;
}

/** Convierte lo escrito en el formulario al tipo que espera la API (los enteros llegan como texto). */
export function coerceVariables(t: Pick<Template, 'variables'>, values: Record<string, unknown>): Record<string, unknown> {
	const out: Record<string, unknown> = {};
	for (const v of t.variables) {
		const x = values[v.key];
		if (v.type === 'int') {
			if (!isEmpty(x)) out[v.key] = Number(x);
		} else if (v.type === 'bool') out[v.key] = !!x;
		else if (v.type === 'secret') {
			if (!isEmpty(x)) out[v.key] = String(x); // un secreto vacío no se envía: no pisa el guardado
		} else if (!isEmpty(x) || v.required) out[v.key] = x ?? '';
	}
	return out;
}
