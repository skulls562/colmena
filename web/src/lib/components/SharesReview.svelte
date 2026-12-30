<script lang="ts">
	// Tras actualizar una Colmena con varias cuentas: quién sigue entrando en los servidores que ahora son de esta, y qué cuentas
	// ganaron poder crear los suyos.
	import { onMount } from 'svelte';
	import { api } from '#lib/api.ts';
	import { t } from '#lib/i18n/index.ts';
	import { can, errorMessage, instances, refreshInstances, session, toast } from '#lib/stores.svelte.ts';
	import type { Share } from '#lib/types.ts';

	let rows = $state<{ id: string; name: string; share: Share }[] | null>(null);
	let error = $state('');
	let busy = $state(false);
	const shares = $derived(!!session.user?.review_shares);
	const accounts = $derived(session.user?.review_accounts ?? []);

	async function load() {
		error = '';
		if (!shares) return void (rows = []);
		try {
			if (!instances.loaded) await refreshInstances();
			const mine = instances.list.filter((i) => can.owns(i));
			rows = (await Promise.all(mine.map(async (i) => (await api.listShares(i.id)).map((share) => ({ id: i.id, name: i.name, share }))))).flat();
		} catch (e) {
			error = errorMessage(e);
		}
	}
	onMount(load);

	async function remove(id: string, s: Share) {
		busy = true;
		try {
			await api.deleteShare(id, s.user_id);
			toast(t('share.removed', { name: s.username }));
		} catch (e) {
			toast(errorMessage(e), 'error');
		}
		await load();
		busy = false;
	}
	async function done() {
		busy = true;
		try {
			await api.sharesReviewed();
			if (session.user) session.user = { ...session.user, review_shares: false, review_accounts: [] };
		} catch (e) {
			toast(errorMessage(e), 'error');
		} finally {
			busy = false;
		}
	}
</script>

{#if error || rows}
	<section class="note review" aria-labelledby="rv-h">
		<h3 id="rv-h">{t(shares ? 'share.reviewTitle' : 'share.reviewAccountsTitle')}</h3>
		{#if accounts.length}
			<p>{t('share.reviewAccounts', { names: accounts.join(', ') })} <a href="/admin">{t('share.reviewAccountsLink')}</a></p>
		{/if}
		{#if shares}<p>{t('share.reviewBody')}</p>{/if}
		{#if error}
			<p class="err" role="alert">{error}</p>
			<div><button class="btn sm" onclick={load}>{t('common.retry')}</button></div>
		{:else}
			{#if shares}<ul>
				{#each rows ?? [] as r (r.id + r.share.user_id)}
					<li>
						<span><strong class="mono">{r.share.username}</strong> · {r.name} <span class="muted">· {t(`share.level.${r.share.level}`)}{#if r.share.modify}, {t('share.modifyShort')}{/if}</span></span>
						<button class="btn sm danger" disabled={busy} onclick={() => remove(r.id, r.share)} aria-label={t('share.removeFrom', { name: r.share.username, server: r.name })}>{t('share.remove')}</button>
					</li>
				{:else}
					<li class="muted">{t('share.reviewNone')}</li>
				{/each}
			</ul>{/if}
			<div><button class="btn sm primary" disabled={busy} onclick={done}>{t('share.reviewDone')}</button></div>
		{/if}
	</section>
{/if}

<style>
	.review {
		display: grid;
		gap: 10px;
		margin-bottom: 16px;
	}
	li {
		display: flex;
		justify-content: space-between;
		align-items: center;
		gap: 12px;
		flex-wrap: wrap;
		padding: 8px 0;
		border-top: 1px solid var(--rule);
		overflow-wrap: anywhere;
	}
</style>
