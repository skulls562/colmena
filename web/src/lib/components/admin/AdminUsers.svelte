<script lang="ts">
	// Las cuentas de este equipo: quién entra, cuánto usa y cuánto puede usar. Nunca qué servidores tiene.
	import { api } from '#lib/api.ts';
	import Avatar from '../Avatar.svelte';
	import ConfirmDialog from '../ConfirmDialog.svelte';
	import EmptyState from '../EmptyState.svelte';
	import FormDialog from '../FormDialog.svelte';
	import Menu, { type MenuItem } from '../Menu.svelte';
	import ProofAsk, { type ProofPending } from '../ProofAsk.svelte';
	import { formatDateTime, formatMb } from '#lib/format.ts';
	import { t } from '#lib/i18n/index.ts';
	import { ROLE_KEY } from '#lib/perms.ts';
	import { errorMessage, session, toast } from '#lib/stores.svelte.ts';
	import type { PatchUserBody, Role, User } from '#lib/types.ts';

	let list = $state<User[] | null>(null);
	let error = $state<string | null>(null);
	let delFor = $state<User | null>(null);
	let delOpen = $state(false);
	let limitsFor = $state<User | null>(null);
	let limitsOpen = $state(false);

	let proof: ReturnType<typeof ProofAsk>;
	const askProof = (p: ProofPending) => proof.ask(p);

	const ROLES: Role[] = ['member', 'admin'];
	const admins = $derived((list ?? []).filter((u) => u.role === 'admin' && !u.suspended).length);
	const last = (u: User) => u.role === 'admin' && !u.suspended && admins <= 1;
	const isMe = (u: User) => u.id === session.user?.id;

	async function load() {
		error = null;
		try {
			list = await api.listUsers();
		} catch (e) {
			error = errorMessage(e);
		}
	}
	$effect(() => {
		load();
	});

	const patch = (u: User, body: Omit<PatchUserBody, 'admin_password'>, done: string): ProofPending['run'] => async (p) => {
		await api.patchUser(u.id, { ...body, ...p });
		toast(done);
		await load();
	};

	function setRole(u: User, role: Role, select: HTMLSelectElement) {
		if (role === u.role) return;
		const label = t(ROLE_KEY[role]);
		askProof({
			title: t('admin.roleConfirmTitle', { name: u.username }),
			lead: t(role === 'admin' ? 'admin.roleAdminLead' : 'admin.roleMemberLead', { name: u.username }),
			run: patch(u, { role }, t('admin.roleSet', { name: u.username, role: label })),
			cancel: () => (select.value = u.role)
		});
	}
	function menu(u: User): MenuItem[] {
		const why = isMe(u) ? t('admin.cantSelf') : t('admin.lastAdmin');
		const off = last(u) || isMe(u);
		return [
			{ key: 'limits', label: t('admin.limits'), disabled: u.role === 'admin', reason: t('admin.limitsAdmin') },
			{ key: 'reset', label: t('admin.resetTotp'), disabled: !u.totp.enabled, reason: t('admin.noTotp') },
			u.suspended ? { key: 'resume', label: t('admin.resume') } : { key: 'suspend', label: t('admin.suspend'), disabled: off, reason: why },
			{ key: 'del', label: t('admin.delete'), danger: true, separator: true, disabled: off, reason: why }
		];
	}
	function pick(u: User, k: string) {
		const name = u.username;
		if (k === 'limits') ((limitsFor = u), (limitsOpen = true));
		else if (k === 'del') ((delFor = u), (delOpen = true));
		else if (k === 'suspend')
			askProof({
				title: t('admin.suspendTitle', { name }),
				lead: t('admin.suspendLead'),
				label: t('admin.suspend'),
				danger: true,
				run: patch(u, { suspended: true }, t('admin.suspendDone', { name }))
			});
		else if (k === 'resume')
			askProof({ title: t('admin.resumeTitle', { name }), lead: t('admin.resumeLead'), label: t('admin.resume'), run: patch(u, { suspended: false }, t('admin.resumeDone', { name })) });
		else if (k === 'reset')
			askProof({
				title: t('admin.resetTitle'),
				lead: t('admin.resetBody', { name }),
				label: t('admin.resetTotp'),
				danger: true,
				run: async (p) => {
					await api.resetUserTotp(u.id, p);
					toast(t('admin.resetDone'));
					await load();
				}
			});
	}
	function limitsText(u: User): string {
		if (u.role === 'admin') return t('admin.noLimits');
		if (!u.can_create) return t('admin.cannotCreate');
		const servers = u.max_servers ? t('admin.maxServersN', { n: u.max_servers }) : '';
		const ram = u.max_ram_mb ? t('admin.maxRamN', { size: formatMb(u.max_ram_mb) }) : '';
		return [servers, ram].filter(Boolean).join(', ') || t('admin.noLimits');
	}
	const whole = (v: unknown) => Number.isInteger(Number(v)) && Number(v) >= 0 && String(v).trim() !== '';
</script>

<div class="leads">
	<p class="muted lead">{t('admin.usersLead')}</p>
	<p class="note warn" role="note">{t('admin.pluginsNote')}</p>
</div>

{#if error}
	<EmptyState tone="error" title={t('admin.errorTitle')} body={error}><button class="btn" onclick={load}>{t('common.retry')}</button></EmptyState>
{:else if !list}
	<div class="skeleton" style="height:200px" aria-busy="true"></div>
{:else}
	<div class="card">
		<table class="tbl">
			<caption class="sr-only">{t('admin.users')}</caption>
			<thead><tr><th>{t('auth.username')}</th><th>{t('admin.role')}</th><th>{t('admin.usage')}</th><th class="tw">{t('acct.totp')}</th><th class="since">{t('admin.created')}</th><th><span class="sr-only">{t('files.actions')}</span></th></tr></thead>
			<tbody>
				{#each list as u (u.id)}
					<tr>
						<td class="mono">{#if u.profile?.avatar}<Avatar at={u.profile.avatar} userId={u.id} size={24} />&nbsp;{/if}{u.username}{#if u.profile?.display_name}<span class="muted dn">{u.profile.display_name}</span>{/if}{#if isMe(u)}<span class="muted">&nbsp;·&nbsp;{t('admin.you')}</span>{/if}
							{#if u.suspended}<br /><span class="tag bad">{t('admin.suspended')}</span>{:else if u.unreviewed}<br /><span class="tag">{t('admin.unreviewed')}</span>{/if}
						</td>
						<td>
							<label class="sr-only" for="role-{u.id}">{t('admin.roleOf', { name: u.username })}</label>
							<select id="role-{u.id}" class="input role" value={u.role} disabled={last(u)} title={last(u) ? t('admin.lastAdmin') : ''} onchange={(e) => setRole(u, e.currentTarget.value as Role, e.currentTarget)}>
								{#each ROLES as o (o)}<option value={o}>{t(ROLE_KEY[o])}</option>{/each}
							</select>
						</td>
						<td class="use">
							{t('admin.usageN', { n: u.usage.servers, on: u.usage.running })}{#if u.usage.ram_mb}&nbsp;·&nbsp;<span class="mono">{formatMb(u.usage.ram_mb)}</span>{/if}
							<span class="muted dn">{limitsText(u)}</span>
						</td>
						<td class="tw">
							{#if u.totp.enabled}<span>{t('admin.totpOn')}</span> <span class="muted">· {t('acct.codesLeft', { n: u.totp.recovery_codes_left })}</span>
							{:else if u.totp.required}<span class="bad">{t('admin.totpMissing')}</span>
							{:else}<span class="muted">{t('admin.totpOff')}</span>{/if}
						</td>
						<td class="since muted">{formatDateTime(u.created_at)}</td>
						<td class="act"><Menu items={menu(u)} label={t('files.actionsFor', { name: u.username })} onpick={(k) => pick(u, k)} /></td>
					</tr>
				{/each}
			</tbody>
		</table>
	</div>
{/if}

<FormDialog
	bind:open={limitsOpen}
	title={t('admin.limitsTitle', { name: limitsFor?.username ?? '' })}
	lead={t('admin.limitsLead')}
	fields={[
		{ key: 'can_create', label: t('admin.canCreate'), type: 'checkbox', value: limitsFor?.can_create ?? false },
		{ key: 'max_servers', label: t('admin.maxServers'), type: 'number', inputmode: 'numeric', value: limitsFor?.max_servers ?? 0, hint: t('admin.zeroNoLimit') },
		{ key: 'max_ram_mb', label: t('admin.maxRam'), type: 'number', inputmode: 'numeric', value: limitsFor?.max_ram_mb ?? 0, hint: t('admin.maxRamHelp') }
	]}
	submitLabel={t('common.save')}
	validate={(v) => ({
		...(whole(v.max_servers) ? {} : { max_servers: t('admin.wholeNumber') }),
		...(whole(v.max_ram_mb) ? {} : { max_ram_mb: t('admin.wholeNumber') })
	})}
	onsubmit={async (v) => {
		const u = limitsFor;
		if (!u) return;
		await askProof({
			title: t('admin.limitsTitle', { name: u.username }),
			lead: t('admin.limitsProof'),
			label: t('common.save'),
			run: patch(u, { can_create: !!v.can_create, max_servers: Number(v.max_servers), max_ram_mb: Number(v.max_ram_mb) }, t('settings.saved'))
		});
	}}
/>
<ProofAsk bind:this={proof} />
<ConfirmDialog
	bind:open={delOpen}
	title={t('admin.deleteTitle', { name: delFor?.username ?? '' })}
	body={delFor?.usage.servers ? t('admin.deleteServersBody', { n: delFor.usage.servers }) : t('admin.deleteBody')}
	requireText={delFor?.username ?? ''}
	confirmLabel={t('admin.delete')}
	onconfirm={async () => {
		const target = delFor;
		if (!target) return;
		// Borrar una cuenta pide la contraseña de quien actúa (y su código, si lo usa).
		await askProof({
			title: t('admin.deleteProofTitle', { name: target.username }),
			lead: t('admin.deleteProofLead'),
			label: t('admin.delete'),
			danger: true,
			run: async (admin) => {
				await api.deleteUser(target.id, target.usage.servers, admin);
				toast(t('admin.deleted', { name: target.username }));
				await load();
			}
		});
	}}
/>

<style>
	.leads {
		display: grid;
		gap: 8px;
		max-width: 64ch;
		margin-bottom: 14px;
	}
	.lead,
	.use {
		font-size: 14px;
	}
	.dn {
		display: block;
		font-family: var(--font);
		font-size: 13px;
	}
	.role {
		min-height: 36px;
		width: auto;
		min-width: 130px;
	}
	.tag {
		display: inline-block;
		margin-top: 4px;
		font-family: var(--font);
		font-size: 13px;
		color: var(--warn-text);
	}
	.bad {
		color: var(--bad-text);
	}
	.act {
		width: 52px;
		text-align: right;
	}
	@media (max-width: 720px) {
		.since,
		.tw {
			display: none;
		}
	}
</style>
