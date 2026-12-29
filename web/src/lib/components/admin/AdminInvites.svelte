<script lang="ts">
	// Enlaces para que alguien cree su propia cuenta. El token solo se ve al crearlo.
	import { api } from '#lib/api.ts';
	import AreaPicker from './AreaPicker.svelte';
	import Dialog from '../Dialog.svelte';
	import FormDialog from '../FormDialog.svelte';
	import ProofAsk from '../ProofAsk.svelte';
	import { formatDateTime } from '#lib/format.ts';
	import { t } from '#lib/i18n/index.ts';
	import { areaChoice, areaPermissions, ROLE_KEY, type AreaChoice } from '#lib/perms.ts';
	import { errorMessage, instances, refreshInstances, toast } from '#lib/stores.svelte.ts';
	import type { AccountInvite } from '#lib/types.ts';

	let list = $state<AccountInvite[]>([]);
	let error = $state('');
	let create = $state(false);
	let link = $state('');
	let linkOpen = $state(false);
	let areas = $state<AreaChoice>(areaChoice(undefined, []));
	let proof: ReturnType<typeof ProofAsk>;
	const local = /^(localhost|127\.|\[::1\])/.test(location.hostname);

	async function load() {
		error = '';
		try {
			list = await api.listInvites();
		} catch (e) {
			error = errorMessage(e);
		}
	}
	$effect(() => {
		load();
		refreshInstances();
	});

	function open() {
		areas = areaChoice(undefined, instances.list.map((i) => i.id));
		create = true;
	}
	async function revoke(v: AccountInvite) {
		try {
			await api.revokeInvite(v.id);
			toast(t('invite.revoked'));
		} catch (e) {
			toast(errorMessage(e), 'error');
		}
		await load();
	}
	async function copy() {
		try {
			await navigator.clipboard.writeText(link);
			toast(t('invite.copied'));
		} catch {
			toast(t('console.copyFail'), 'error');
		}
	}
</script>

<section class="inv" aria-labelledby="h-inv">
	<div class="head">
		<div>
			<h2 id="h-inv">{t('invite.title')}</h2>
			<p class="muted lead">{t('invite.lead')}</p>
		</div>
		<button class="btn" onclick={open}>{t('invite.new')}</button>
	</div>
	{#if error}<p class="err" role="alert">{error}</p>{/if}
	<ul class="card">
		{#each list as v (v.id)}
			<li>
				<span><strong>{v.label || t('invite.noLabel')}</strong> <span class="muted">· {t(ROLE_KEY[v.role])} · {t('invite.expires', { date: formatDateTime(v.expires_at) })}</span></span>
				<button class="btn sm danger" onclick={() => revoke(v)}>{t('invite.revoke')}</button>
			</li>
		{:else}
			<li class="muted">{t('invite.none')}</li>
		{/each}
	</ul>
</section>

<FormDialog
	bind:open={create}
	title={t('invite.new')}
	lead={t('invite.lead')}
	fields={[
		{ key: 'label', label: t('invite.label'), autocomplete: 'off', optional: true },
		{ key: 'role', label: t('admin.role'), type: 'select', value: 'viewer', options: (['viewer', 'operator'] as const).map((r) => ({ value: r, label: t(ROLE_KEY[r]) })), hint: t('admin.roleHelp') },
		{ key: 'can_modify', label: t('admin.modify'), type: 'checkbox', value: false, hint: t('admin.modifyHelp') },
		{ key: 'hours', label: t('invite.hours'), type: 'select', value: '72', options: [1, 24, 72, 168].map((n) => ({ value: String(n), label: t('invite.hoursOption', { n }) })) }
	]}
	submitLabel={t('invite.create')}
	onsubmit={async (v) => {
		const role = v.role === 'operator' ? 'operator' : 'viewer';
		const body = {
			label: String(v.label).trim(),
			role,
			...(role === 'operator' && v.can_modify ? { can_modify: true } : {}),
			permissions: areaPermissions($state.snapshot(areas)),
			hours: Number(v.hours)
		} as const;
		await proof.ask({
			title: t('invite.proofTitle'),
			lead: t('invite.proofLead'),
			label: t('invite.create'),
			run: async (admin) => {
				const made = await api.createInvite({ ...body, ...admin });
				link = `${location.origin}/invitacion#${made.token}`;
				linkOpen = true;
				await load();
			}
		});
	}}
>
	{#snippet children()}<AreaPicker bind:value={areas} />{/snippet}
</FormDialog>
<!-- El enlace no se queda en memoria con el diálogo cerrado. -->
<Dialog bind:open={linkOpen} label={t('invite.linkTitle')} onclose={() => (link = '')}>
	<div class="dlg">
		<h2>{t('invite.linkTitle')}</h2>
		<p>{t('invite.linkOnce')}</p>
		{#if local}<p class="note warn">{t('invite.linkLocal')}</p>{/if}
		<p class="mono link">{link}</p>
		<button class="btn primary" onclick={copy}>{t('invite.copy')}</button>
	</div>
</Dialog>
<ProofAsk bind:this={proof} />

<style>
	.inv {
		display: grid;
		gap: 10px;
		margin-top: 24px;
	}
	.head {
		display: flex;
		justify-content: space-between;
		align-items: flex-start;
		gap: 12px;
		flex-wrap: wrap;
	}
	.lead {
		font-size: 14px;
		max-width: 60ch;
	}
	li {
		display: flex;
		justify-content: space-between;
		align-items: center;
		gap: 12px;
		flex-wrap: wrap;
		padding: 10px 14px;
		overflow-wrap: anywhere;
	}
	li + li {
		border-top: 1px solid var(--rule);
	}
	.dlg {
		display: grid;
		gap: 12px;
		padding: 20px;
	}
	.link {
		font-size: 13px;
		overflow-wrap: anywhere;
		user-select: all;
	}
</style>
