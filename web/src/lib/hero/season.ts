// Temporada de invierno de la portada: del 1 de diciembre al 6 de enero, con la fecha del navegador.
export type SeasonPref = 'auto' | 'on' | 'off';

export const seasonPref = (v: unknown): SeasonPref => (v === 'on' || v === 'off' ? v : 'auto');

export function inSeason(date: Date): boolean {
	const month = date.getMonth();
	return month === 11 || (month === 0 && date.getDate() <= 6);
}

export const winter = (pref: SeasonPref, date: Date): boolean => (pref === 'auto' ? inSeason(date) : pref === 'on');
