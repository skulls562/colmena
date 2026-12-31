/** Bot de Discord: ajustes de la dueña del equipo y el vínculo de cada cuenta (docs/API.md). */
import type { AdminProof } from './types';

/** Qué bot se usa: ninguno, el de una central ajena o el de este equipo. */
export type DiscordMode = 'off' | 'shared' | 'own';
/** Problemas del bot compartido: los dice la conexión con la central. */
export type HubProblem = 'hub_offline' | 'hub_refused' | 'hub_version' | 'hub_identity' | 'hub_replaced';

export interface DiscordHub {
	address: string;
	/** Clave pública de la central: no es un secreto. */
	key: string;
	invite_url: string;
}

export interface DiscordSettings {
	mode: DiscordMode;
	/** Sin central no se ofrece el bot compartido. `custom`: la puso la dueña del equipo; si no, viene con Colmena. */
	hub: (DiscordHub & { custom: boolean }) | null;
	token_set: boolean;
	connected: boolean;
	/** El compartido no se conecta hasta que alguien pide un código. */
	idle: boolean;
	name: string;
	/** Añade el bot propio a un Discord (vacío hasta que Discord dice qué aplicación es) o lleva al Discord del compartido. */
	invite_url: string;
	problem: string;
	problem_code?: 'token' | 'refused' | 'key' | 'connection' | HubProblem;
}

export interface DiscordAccount {
	enabled: boolean;
	mode: DiscordMode;
	bot_name: string;
	linked: boolean;
	discord_name: string;
	linked_at: string | null;
	/** Solo con el bot compartido: el equipo de la central, el Discord donde está el bot y qué le pasa a la conexión. */
	hub?: string;
	invite_url?: string;
	problem_code?: HubProblem;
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
	discordSetMode(mode: DiscordMode, proof: AdminProof): Promise<DiscordSettings>;
	discordSaveHub(hub: DiscordHub, proof: AdminProof): Promise<DiscordSettings>;
	discordRemoveHub(proof: AdminProof): Promise<DiscordSettings>;
	discordAccount(): Promise<DiscordAccount>;
	/** Con el código se maneja la cuenta desde Discord: pide la contraseña (y el segundo factor, si lo hay). */
	discordNewCode(proof: { password: string; code?: string }): Promise<DiscordCode>;
	discordUnlink(): Promise<void>;
}

type Request = <T>(method: string, path: string, body?: unknown) => Promise<T>;

export function createDiscordClient(request: Request): DiscordBackend {
	return {
		discordSettings: () => request('GET', '/api/settings/discord'),
		discordSaveToken: (token, proof) => request('PUT', '/api/settings/discord', { token, ...proof }),
		discordRemoveToken: (proof) => request('DELETE', '/api/settings/discord', proof),
		discordSetMode: (mode, proof) => request('PUT', '/api/settings/discord', { mode, ...proof }),
		discordSaveHub: (hub, proof) => request('PUT', '/api/settings/discord/hub', { ...hub, ...proof }),
		discordRemoveHub: (proof) => request('DELETE', '/api/settings/discord/hub', proof),
		discordAccount: () => request('GET', '/api/me/discord'),
		discordNewCode: (proof) => request('POST', '/api/me/discord/code', proof),
		discordUnlink: () => request<void>('DELETE', '/api/me/discord')
	};
}

/** Solo se enseña como enlace una invitación que va de verdad a Discord. */
export const isInviteUrl = (url: string) => url.startsWith('https://discord.com/oauth2/authorize?');
/** La invitación al Discord donde está el bot compartido (lo mismo que comprueba internal/discord/sharedhub.go). */
export const isGuildInvite = (url: string | undefined) => /^https:\/\/discord\.gg\/[A-Za-z0-9-]{2,64}$/.test(url ?? '');
/** El nombre del equipo de una central, para enseñarlo. */
export const hubHost = (hub: DiscordHub | null) => (hub && URL.canParse(hub.address) ? new URL(hub.address).hostname : '');
