/** Bot de Discord: ajustes de la dueña del equipo y el vínculo de cada cuenta (docs/API.md). */
import type { AdminProof } from './types';

export interface DiscordSettings {
	token_set: boolean;
	connected: boolean;
	name: string;
	/** Vacío hasta que Discord dice qué aplicación es. */
	invite_url: string;
	problem: string;
	problem_code?: 'token' | 'refused' | 'key' | 'connection';
}

export interface DiscordAccount {
	enabled: boolean;
	bot_name: string;
	linked: boolean;
	discord_name: string;
	linked_at: string | null;
}

export interface DiscordCode {
	code: string;
	expires_at: string;
}

export interface DiscordBackend {
	discordSettings(): Promise<DiscordSettings>;
	/** El token viaja una vez y no vuelve. */
	discordSaveToken(token: string, proof: AdminProof): Promise<DiscordSettings>;
	discordRemoveToken(proof: AdminProof): Promise<DiscordSettings>;
	discordAccount(): Promise<DiscordAccount>;
	discordNewCode(): Promise<DiscordCode>;
	discordUnlink(): Promise<void>;
}

type Request = <T>(method: string, path: string, body?: unknown) => Promise<T>;

export function createDiscordClient(request: Request): DiscordBackend {
	return {
		discordSettings: () => request('GET', '/api/settings/discord'),
		discordSaveToken: (token, proof) => request('PUT', '/api/settings/discord', { token, ...proof }),
		discordRemoveToken: (proof) => request('DELETE', '/api/settings/discord', proof),
		discordAccount: () => request('GET', '/api/me/discord'),
		discordNewCode: () => request('POST', '/api/me/discord/code'),
		discordUnlink: () => request<void>('DELETE', '/api/me/discord')
	};
}

/** Solo se enseña como enlace una invitación que va de verdad a Discord. */
export const isInviteUrl = (url: string) => url.startsWith('https://discord.com/oauth2/authorize?');
