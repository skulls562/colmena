import { afterEach, describe, expect, it, vi } from 'vitest';
import { applyProfileLocale } from '../src/lib/i18n';
import { fromApiUser } from '../src/lib/model';
import { homePath, shownName } from '../src/lib/profile';

const user = (profile: object, totp = { enabled: false, required: false }) => fromApiUser({ id: '1', username: 'ana', role: 'member', totp, profile });

describe('perfil', () => {
	afterEach(() => vi.unstubAllGlobals());

	it('nombre visible e inicio', () => {
		expect(shownName(user({}))).toBe('ana');
		expect(shownName(user({ display_name: 'Ana M' }))).toBe('Ana M');
		expect(homePath(user({ home: 'today' }))).toBe('/hoy');
		expect(homePath(user({ home: 'instance:abc' }))).toBe('/i/abc');
		expect(homePath(user({ home: 'https://otro.sitio' }))).toBe('/');
		expect(homePath(user({ home: 'today' }, { enabled: false, required: true }))).toBe('/cuenta');
	});

	it('el idioma del perfil recarga una sola vez y nunca sin poder guardarlo', () => {
		const data = new Map<string, string>([['colmena.lang', 'es']]);
		vi.stubGlobal('localStorage', { getItem: (k: string) => data.get(k) ?? null, setItem: (k: string, v: string) => data.set(k, v) });
		const reload = vi.fn();
		applyProfileLocale('en', reload);
		applyProfileLocale('en', reload);
		applyProfileLocale('', reload);
		expect(reload).toHaveBeenCalledTimes(1);
		vi.stubGlobal('localStorage', { getItem: () => null, setItem: () => {} });
		applyProfileLocale('en', reload);
		expect(reload).toHaveBeenCalledTimes(1);
	});
});
