import es from './es';
import en from './en';

export type MessageKey = keyof typeof es;
type Dict = Partial<Record<MessageKey, string>>;

const dicts: Record<string, Dict> = { es, en };
let locale = 'es';

export function setLocale(l: string) {
	if (dicts[l]) locale = l;
}
export function getLocale() {
	return locale;
}

/**
 * Traduce con marcadores {nombre}. Si falta la clave en el idioma actual, cae al español.
 * Plural: con `n: 1`, si existe la clave hermana `<clave>One` se usa esa («1 cosa», no «1 cosas»).
 */
export function t(key: MessageKey, params?: Record<string, string | number>): string {
	const one = params?.n === 1 ? (`${key}One` as MessageKey) : undefined;
	const raw = (one && (dicts[locale]?.[one] ?? es[one])) || dicts[locale]?.[key] || es[key] || key;
	if (!params) return raw;
	return raw.replace(/\{(\w+)\}/g, (_, k: string) => String(params[k] ?? `{${k}}`));
}
