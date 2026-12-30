<script lang="ts">
	// Las cuentas de este equipo: quién entra y cuánto usa. Nunca qué servidores tiene. Lo único que se puede es quitarlas.
	import { api } from '#lib/api.ts';
	import Avatar from '../Avatar.svelte';
	import ConfirmDialog from '../ConfirmDialog.svelte';
	import EmptyState from '../EmptyState.svelte';
	import ProofAsk, { type ProofPending } from '../ProofAsk.svelte';
	import { formatDateTime, formatMb } from '#lib/format.ts';
	import { t } from '#lib/i18n/index.ts';
	import { ROLE_KEY } from '#lib/perms.ts';
	import { errorMessage, session, toast } from '#lib/stores.svelte.ts';
	import type { User } from '#lib/types.ts';

	let list = $state<User[] | null>(null);
	let error = $state<string | null>(null);
	let delFor = $state<User | null>(null);
	let delOpen = $state(false);

	let proof: ReturnType<typeof ProofAsk>;
	const askProof = (p: ProofPending) => proof.ask(p);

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
	<div class="card scroll">
		<table class="tbl">
			<caption class="sr-only">{t('admin.users')}</caption>
			<thead><tr><th>{t('auth.username')}</th><th>{t('admin.role')}</th><th>{t('admin.usage')}</th><th class="tw">{t('acct.totp')}</th><th class="since">{t('admin.created')}</th><th><span class="sr-only">{t('files.actions')}</span></th></tr></thead>
			<tbody>
				{#each list as u (u.id)}
					<tr>
						<td class="mono">{#if u.profile?.avatar}<Avatar at={u.profile.avatar} userId={u.id} size={24} />&nbsp;{/if}{u.username}{#if u.profile?.display_name}<span class="muted dn">{u.profile.display_name}</span>{/if}{#if isMe(u)}<span class="muted">&nbsp;·&nbsp;{t('admin.you')}</span>{/if}</td>
						<td>{t(ROLE_KEY[u.role])}</td>
						<td class="use">
							{t('admin.usageN', { n: u.usage.servers, on: u.usage.running })}{#if u.usage.ram_mb}&nbsp;·&nbsp;<span class="mono">{formatMb(u.usage.ram_mb)}</span>{/if}
						</td>
						<td class="tw">
							{#if u.totp.enabled}<span>{t('admin.totpOn')}</span> <span class="muted">· {t('acct.codesLeft', { n: u.totp.recovery_codes_left })}</span>
							{:else if u.totp.required}<span class="bad">{t('admin.totpMissing')}</span>
							{:else}<span class="muted">{t('admin.totpOff')}</span>{/if}
						</td>
						<td class="since muted">{formatDateTime(u.created_at)}</td>
						<td class="act">{#if !isMe(u)}<button type="button" class="btn sm danger" aria-label="{t('admin.delete')}: {u.username}" onclick={() => ((delFor = u), (delOpen = true))}>{t('admin.delete')}</button>{/if}</td>
					</tr>
				{/each}
			</tbody>
		</table>
	</div>
{/if}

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
	.scroll {
		overflow-x: auto;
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
	.bad {
		color: var(--bad-text);
	}
	.act {
		width: 1%;
		text-align: right;
	}
	@media (max-width: 720px) {
		.since,
		.tw {
			display: none;
		}
		.scroll :global(:is(th, td)) {
			padding-inline: 6px;
		}
	}
</style>
