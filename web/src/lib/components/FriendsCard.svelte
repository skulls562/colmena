<script lang="ts">
	/** Los amigos con los que esta cuenta se presta servidores: su código, el de ellos y los números para comprobarlos. */
	import HandWaving from 'phosphor-svelte/lib/HandWaving';
	import { api } from '#lib/api.ts';
	import { t } from '#lib/i18n/index.ts';
	import { errorMessage, toast } from '#lib/stores.svelte.ts';
	import type { Friend } from '#lib/types.ts';
	import ConfirmDialog from './ConfirmDialog.svelte';
	import Panel from './Panel.svelte';

	let me = $state<{ code: string; number: string } | null>(null);
	let friends = $state<Friend[]>([]);
	let name = $state('');
	let code = $state('');
	let error = $state('');
	let busy = $state(false);
	let gone = $state<Friend | null>(null);
	let asking = $state(false);

	async function run(fn: () => Promise<void>) {
		if (busy) return;
		busy = true;
		error = '';
		try {
			await fn();
		} catch (e) {
			error = errorMessage(e);
		} finally {
			busy = false;
		}
	}
	async function load() {
		const r = await api.friends();
		me = r.me;
		friends = r.friends;
	}
	$effect(() => {
		load().catch((e) => (error = errorMessage(e)));
	});
	const copy = () =>
		run(async () => {
			await navigator.clipboard.writeText(me?.code ?? '');
			toast(t('loan.copied'));
		});
	const add = (e: SubmitEvent) => {
		e.preventDefault();
		return run(async () => {
			await api.addFriend({ name: name.trim(), code: code.trim() });
			name = code = '';
			toast(t('loan.friendAdded'));
			await load();
		});
	};
	const remove = () =>
		run(async () => {
			if (!gone) return;
			await api.removeFriend(gone.id);
			await load();
		});
</script>

<Panel id="h-friends" title={t('loan.friends')} icon={HandWaving} hue="honey" badge={t('loan.beta')} badgeHue="orchid">
	<p class="muted">{t('loan.friendsLead')}</p>
	{#if me}
		<div>
			<h3>{t('loan.myCode')}</h3>
			<p class="mono code">{me.code}</p>
			<p class="hint">{t('loan.myCodeHint')}</p>
			<button type="button" class="btn sm" onclick={copy}>{t('loan.copy')}</button>
		</div>
		<div>
			<h3>{t('loan.myNumber')}</h3>
			<p class="mono">{me.number}</p>
			<p class="hint">{t('loan.numberHint')}</p>
		</div>
		{#if friends.length}
			<ul>
				{#each friends as f (f.id)}
					<li>
						<span class="who"><strong>{f.name}</strong><span class="hint">{t('loan.friendNumber')}</span><span class="mono">{f.number}</span></span>
						<button type="button" class="btn sm" disabled={busy} onclick={() => ((gone = f), (asking = true))} aria-label="{t('loan.remove')} {f.name}">{t('loan.remove')}</button>
					</li>
				{/each}
			</ul>
		{:else}
			<p class="muted">{t('loan.noFriends')}</p>
		{/if}
		<form onsubmit={add}>
			<div class="field">
				<label for="fr-name">{t('loan.friendName')}</label>
				<input id="fr-name" class="input" bind:value={name} maxlength="40" autocomplete="off" />
			</div>
			<div class="field">
				<label for="fr-code">{t('loan.friendCode')}</label>
				<input id="fr-code" class="input mono" bind:value={code} autocomplete="off" autocapitalize="off" spellcheck="false" />
			</div>
			<div><button class="btn" disabled={busy || !name.trim() || !code.trim()}>{t('loan.addFriend')}</button></div>
		</form>
	{/if}
	{#if error}<p class="err" role="alert">{error}</p>{/if}
</Panel>
<ConfirmDialog bind:open={asking} title={t('loan.removeTitle', { friend: gone?.name ?? '' })} body={t('loan.removeBody')} confirmLabel={t('loan.remove')} onconfirm={remove} />

<style>
	p {
		margin: 0;
	}
	h3 {
		font-size: 15px;
	}
	.code {
		margin: 6px 0;
		padding: 10px 12px;
		border: 1px solid var(--rule);
		border-radius: var(--r-card);
		user-select: all;
		overflow-wrap: anywhere;
	}
	.hint {
		margin-bottom: 6px;
	}
	form,
	ul {
		display: grid;
		gap: 12px;
		margin: 0;
		padding: 0;
		list-style: none;
	}
	li {
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		justify-content: space-between;
		gap: 8px 12px;
	}
	.who {
		display: grid;
		min-width: 0;
		font-size: 14px;
		overflow-wrap: anywhere;
	}
</style>
