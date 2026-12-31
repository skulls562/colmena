import { describe, expect, it, vi } from 'vitest';
import { createDiscordClient, isInviteUrl } from '../src/lib/discord';
import es from '../src/lib/i18n/es.discord';
import en from '../src/lib/i18n/en.discord';

describe('bot de Discord', () => {
	it('cliente: rutas, métodos y el token solo de ida', async () => {
		const request = vi.fn(async () => ({}) as never);
		const c = createDiscordClient(request);
		const proof = { admin_password: 'x', admin_code: '' };
		await c.discordSettings();
		await c.discordSaveToken('t', proof);
		await c.discordRemoveToken(proof);
		await c.discordAccount();
		await c.discordNewCode({ password: 'p', code: '123456' });
		await c.discordUnlink();
		expect(request.mock.calls).toEqual([
			['GET', '/api/settings/discord'],
			['PUT', '/api/settings/discord', { token: 't', ...proof }],
			['DELETE', '/api/settings/discord', proof],
			['GET', '/api/me/discord'],
			['POST', '/api/me/discord/code', { password: 'p', code: '123456' }],
			['DELETE', '/api/me/discord']
		]);
	});

	it('solo enlaza invitaciones de Discord', () => {
		expect(isInviteUrl('https://discord.com/oauth2/authorize?client_id=1')).toBe(true);
		expect(isInviteUrl('javascript:alert(1)')).toBe(false);
		expect(isInviteUrl('https://discord.com.evil.test/oauth2/authorize?x')).toBe(false);
		expect(isInviteUrl('')).toBe(false);
	});

	it('español e inglés tienen las mismas claves y marcadores', () => {
		const ph = (s: string) => [...s.matchAll(/\{(\w+)\}/g)].map((m) => m[1]).sort();
		expect(Object.keys(en).sort()).toEqual(Object.keys(es).sort());
		for (const k of Object.keys(es) as (keyof typeof es)[]) expect(ph(en[k])).toEqual(ph(es[k]));
	});
});
