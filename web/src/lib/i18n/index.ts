import es from './es';
import en from './en';
import { PROPS_EN, SOFTWARE_EN, type PropCatalogField } from './en.catalog';
import { RECIPES_EN, RECIPE_DEP_WHY_EN, type RecipeCatalogField } from './en.recipes';

export type { PropCatalogField, PropCatalogText } from './en.catalog';
export type { RecipeCatalogField, RecipeCatalogText } from './en.recipes';

export type MessageKey = keyof typeof es;
type Dict = Partial<Record<MessageKey, string>>;

export const LOCALES = ['es', 'en'] as const;
export type Locale = (typeof LOCALES)[number];
export const LOCALE_STORAGE_KEY = 'colmena.lang';

const dicts: Record<string, Dict> = { es, en };
let locale: Locale = 'es';

const isLocale = (l: unknown): l is Locale => (LOCALES as readonly unknown[]).includes(l);

export function setLocale(l: string) {
	if (!isLocale(l)) return;
	locale = l;
	if (typeof document !== 'undefined') document.documentElement.lang = l;
}
export function getLocale(): Locale {
	return locale;
}

/** Idioma para `Intl` y `toLocaleString`: el mismo que el de la interfaz. */
export const intlLocale = (): string => locale;

/** Idioma del navegador (`navigator.language`) reducido a uno de los nuestros; si no lo tenemos, español. */
export function detectLocale(languages: readonly string[] | undefined): Locale {
	for (const raw of languages ?? []) {
		const base = raw.toLowerCase().split('-')[0];
		if (isLocale(base)) return base;
	}
	return 'es';
}

/**
 * Arranque: usa el idioma guardado; en la primera visita mira `navigator.language`, lo guarda y no envía nada fuera.
 * Sin `localStorage` (pruebas, modo privado estricto) deja el español.
 */
export function initLocale(): Locale {
	if (typeof localStorage === 'undefined') return locale;
	let chosen: string | null = null;
	try {
		chosen = localStorage.getItem(LOCALE_STORAGE_KEY);
	} catch {
		/* almacenamiento bloqueado: se usa el idioma del navegador sin guardarlo */
	}
	if (!isLocale(chosen)) {
		chosen = detectLocale(typeof navigator === 'undefined' ? undefined : [...(navigator.languages ?? []), navigator.language]);
		try {
			localStorage.setItem(LOCALE_STORAGE_KEY, chosen);
		} catch {
			/* sin guardar */
		}
	}
	setLocale(chosen);
	return locale;
}

/** Cambio explícito del usuario: se guarda y la interfaz se recarga para que todo el texto cambie a la vez. */
export function chooseLocale(l: Locale, reload: () => void = () => location.reload()) {
	try {
		localStorage.setItem(LOCALE_STORAGE_KEY, l);
	} catch {
		/* sin guardar: vale para esta visita */
	}
	setLocale(l);
	reload();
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

/**
 * Traduce un texto de `server.properties` (Label, Description o Locked) por `Setting.Key`.
 * En español, si el valor llega vacío o si no hay traducción, devuelve tal cual lo que mandó la API.
 */
export function tProp(key: string, field: PropCatalogField, fallback: string): string {
	if (!fallback || locale !== 'en') return fallback;
	return PROPS_EN[key]?.[field] ?? fallback;
}

/**
 * Traduce la descripción de un software de Minecraft por `Software.ID`.
 * En español, si el valor llega vacío o si no hay traducción, devuelve tal cual lo que mandó la API.
 */
export function tSoftware(id: string, fallback: string): string {
	if (!fallback || locale !== 'en') return fallback;
	return SOFTWARE_EN[id] ?? fallback;
}

/**
 * Traduce el nombre o el resumen de una receta por `Recipe.ID`.
 * En español, si el valor llega vacío o si no hay traducción, devuelve tal cual lo que mandó la API.
 */
export function tRecipe(id: string, field: RecipeCatalogField, fallback: string): string {
	if (!fallback || locale !== 'en') return fallback;
	return RECIPES_EN[id]?.[field] ?? fallback;
}

/**
 * Traduce el motivo (`why`) de un elemento de una receta por `Recipe.ID` e `Item.ID`.
 * En español, si el valor llega vacío o si no hay traducción, devuelve tal cual lo que mandó la API.
 */
export function tRecipeWhy(recipeId: string, itemId: string, fallback: string): string {
	if (!fallback || locale !== 'en') return fallback;
	const hit = RECIPES_EN[recipeId]?.why[itemId];
	if (hit) return hit;
	if (fallback === 'Lo necesita otro de la receta.') return RECIPE_DEP_WHY_EN;
	return fallback;
}

/**
 * Traduce una nota de una receta por `Recipe.ID` y posición.
 * En español, si el valor llega vacío o si no hay traducción, devuelve tal cual lo que mandó la API.
 */
export function tRecipeNote(recipeId: string, index: number, fallback: string): string {
	if (!fallback || locale !== 'en') return fallback;
	return RECIPES_EN[recipeId]?.notes?.[index] ?? fallback;
}
