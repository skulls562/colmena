// Traducciones al inglés de avisos de acceso (`internal/api/access.go`) y ficha de invitación (`internal/api/minecraft_invite.go`).

export const ACCESS_WARNINGS_EN: Record<string, string> = {
	'access.offline_gate':
		'This server does not verify Minecraft accounts: names can be spoofed, so what really decides is the address each person connects from. Only approve people you know are trying to join.',
	'access.offline':
		'This server does not verify Minecraft accounts: anyone can join under someone else’s name, including an operator’s. Use “Ask before joining” or turn on “Verify Minecraft accounts”.',
	'access.open_internet': 'Published on the Internet with no filter: anyone who knows the address can join.',
	'access.no_real_ip':
		'To the game, everyone coming through Colmena appears from 127.0.0.1: do not IP-ban from inside the game (ban-ip) or you will kick everyone. Revoke access from here instead.',
	'access.wake_offline':
		'“Start on join” does not work without “Ask before joining” while Minecraft accounts are not verified: anyone could spoof a name to wake it up.'
};

export const INVITE_WARNINGS_EN: Record<string, string> = {
	...ACCESS_WARNINGS_EN,
	'invite.tunnel_closed': 'The tunnel is not open right now: the address will work once the server is running and the tunnel is connected.',
	'invite.playit': 'The Playit address only works while the Playit program is open on this machine.',
	'invite.tailscale': 'The Tailscale address only works for people you share this machine with in Tailscale.',
	'invite.loopback': 'That address only works on this machine.',
	'invite.local':
		'That address only works on your local network (home Wi-Fi). For friends outside, publish the server with the tunnel or forward the port on your router and share your public address.',
	'invite.restart_required': 'You changed who can join: it takes effect on the next restart.'
};

export interface InviteCardInput {
	name: string;
	mc_version: string;
	address: string;
	scope: string;
	mode: string;
	offline_mode: boolean;
	mods?: string;
	invite: { expires_at: string } | null;
	steps: string[];
	step_codes?: string[];
	text: string;
	warnings: string[];
	warning_codes?: string[];
}

export function buildInviteStepsEn(c: InviteCardInput): string[] {
	const codes = c.step_codes?.length
		? c.step_codes
		: [
				...(c.mods ? ['mods'] : []),
				...(c.scope === 'tailscale' ? ['tailscale'] : []),
				'open_game',
				'add_server',
				...(c.mode === 'gate' ? ['gate'] : c.mode === 'whitelist' ? ['whitelist'] : []),
				...(!c.offline_mode ? ['purchased_account'] : [])
			];
	return codes.map((code, i) => {
		switch (code) {
			case 'mods':
				return `Install ${c.mods || 'the required loader'} and the same mods as the server: ask me for them.`;
			case 'tailscale':
				return 'Install Tailscale, sign in with your account and accept the invite I send you.';
			case 'open_game':
				return `Open Minecraft Java Edition${c.mc_version ? ` ${c.mc_version}` : ''} and go to Multiplayer.`;
			case 'add_server':
				return `Click “Add Server” and enter this address: ${c.address}`;
			case 'gate':
				return 'The first time it will say “Private server”: that is normal. Let me know, I will approve you and then join again.';
			case 'whitelist':
				return 'Tell me your exact Minecraft username first so I can add you to the allowlist.';
			case 'purchased_account':
				return 'A purchased Minecraft Java account is required.';
			default:
				return c.steps[i] ?? '';
		}
	});
}

function formatInviteExpiryUtc(iso: string): string {
	const ms = Date.parse(iso);
	if (!Number.isFinite(ms)) return iso;
	const d = new Date(ms);
	const p = (n: number) => String(n).padStart(2, '0');
	return `${d.getUTCFullYear()}-${p(d.getUTCMonth() + 1)}-${p(d.getUTCDate())} ${p(d.getUTCHours())}:${p(d.getUTCMinutes())}`;
}

export function buildInviteTextEn(c: InviteCardInput, steps: readonly string[]): string {
	const lines = [`I’m inviting you to my Minecraft server “${c.name}”.`, ''];
	steps.forEach((step, i) => lines.push(`${i + 1}. ${step}`));
	if (c.scope === 'local') lines.push('', 'You need to be on the same network as me.');
	if (c.invite) lines.push('', `This address is just for you and is valid until ${formatInviteExpiryUtc(c.invite.expires_at)} (UTC).`);
	return lines.join('\n');
}
