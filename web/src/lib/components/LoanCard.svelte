<script lang="ts">
	/** Prestar un servidor a un amigo, devolver uno prestado y recuperarlo (pestaña Copias). Solo para su dueña. */
	import { api } from '#lib/api.ts';
	import { relativeTime } from '#lib/format.ts';
	import { t } from '#lib/i18n/index.ts';
	import { canDownload, canRecover } from '#lib/loans.ts';
	import { can, errorMessage, loans, refreshLoans, syncs } from '#lib/stores.svelte.ts';
	import type { TaskWatcher } from '#lib/tasks.svelte.ts';
	import type { Friend, Instance, Task } from '#lib/types.ts';
	import ConfirmDialog from './ConfirmDialog.svelte';
	import ReceiveLoan from './ReceiveLoan.svelte';

	let { instance, watcher }: { instance: Instance; watcher: TaskWatcher | null } = $props();
	const s = $derived(loans.map[instance.id]);
	const role = $derived(s?.role ?? '');
	const friend = $derived(s?.friend ?? '');
	const stopped = $derived(instance.state === 'stopped' || instance.state === 'crashed');
	const shown = $derived(can.owns(instance) && (loans.on || !!role));

	let friends = $state<Friend[] | null>(null);
	let to = $state('');
	let error = $state('');
	let ask = $state<'lend' | 'return' | 'recover'>('lend');
	let asking = $state(false);
	const target = $derived(friends?.find((f) => f.id === to)?.name ?? '');
	const working = $derived(!!watcher?.active.length);

	$effect(() => {
		if (!shown || role || !loans.on) return;
		api.friends().then((r) => (friends = r.friends), (e) => (error = errorMessage(e)));
	});
	// Al acabar una tarea el préstamo pudo cambiar: se mira ya, sin esperar al sondeo.
	$effect(() => watcher?.onFinished(() => void refreshLoans()));

	const confirm = (what: typeof ask) => ((ask = what), (asking = true));
	async function go() {
		error = '';
		try {
			const task: Task = await (ask === 'lend' ? api.lendServer(instance.id, to) : ask === 'return' ? api.returnServer(instance.id) : api.recoverServer(instance.id));
			watcher?.apply(task);
		} catch (e) {
			error = errorMessage(e);
		}
	}
	const words = $derived(
		ask === 'lend'
			? { title: t('loan.lendTitle', { name: instance.name }), body: `${t('loan.lendBody', { friend: target })} ${t('loan.trust')}`, yes: t('loan.lend') }
			: ask === 'return'
				? { title: t('loan.returnTitle', { name: instance.name }), body: t('loan.returnBody', { friend }), yes: t('loan.return') }
				: { title: t('loan.recoverTitle'), body: t(role === 'borrowed' ? 'loan.recoverSent' : 'loan.recoverLent', { friend }), yes: t('loan.recover') }
	);
</script>

{#if shown}
	<section class="settings" aria-labelledby="bk-loan">
		<div class="top"><h2 id="bk-loan">{t('loan.title')}</h2><span class="comb-badge" data-hue="orchid">{t('loan.beta')}</span></div>
		{#if s && role}
			<p>{t(s.state === 'here' || s.state === 'arriving' ? 'loan.borrowedFrom' : role === 'borrowed' ? 'loan.sentTo' : 'loan.lentTo', { friend, when: s.at ? relativeTime(s.at) : '' })}</p>
			{#if canDownload(s)}<p class="muted">{t('loan.downloadLent', { friend })}</p>{/if}
			{#if s.cleared}<p class="muted">{t(canDownload(s) ? 'loan.cleared' : 'loan.missing', { n: s.cleared })}</p>{/if}
			{#if s.left_out?.length && canDownload(s)}
				<p class="muted">{t('loan.leftOut')}</p>
				<ul class="mono">{#each s.left_out as name (name)}<li>{name}</li>{/each}</ul>
			{/if}
			{#if s.state === 'here' && !stopped}<p class="muted">{t('loan.stopFirstReturn')}</p>{/if}
			<div class="acts">
				{#if canDownload(s)}<button type="button" class="btn primary" onclick={() => api.download({ kind: 'loan', id: instance.id })}>{t('loan.download')}</button>{/if}
				{#if s.state === 'here'}<button type="button" class="btn primary" disabled={!stopped || working || s.blocked} onclick={() => confirm('return')}>{t('loan.return')}</button>{/if}
				{#if canRecover(s)}<button type="button" class="btn" disabled={working} onclick={() => confirm('recover')}>{t('loan.recover')}</button>{/if}
			</div>
			{#if role === 'lent'}<ReceiveLoan back />{/if}
		{:else}
			<p>{t('loan.lead')}</p>
			<p class="muted">{t('loan.whatGoes')}</p>
			<p class="note" role="note">{t('loan.trust')}</p>
			{#if syncs.map[instance.id]}
				<p class="muted">{t('loan.synced')}</p>
			{:else if friends && !friends.length}
				<p class="muted">{t('loan.needFriend')}</p>
				<div><a class="btn" href="/cuenta?seccion=conexiones">{t('loan.goFriends')}</a></div>
			{:else if friends}
				{#if !stopped}<p class="muted">{t('loan.stopFirst')}</p>{/if}
				<div class="acts">
					<label for="loan-to-{instance.id}">{t('loan.to')}</label>
					<select id="loan-to-{instance.id}" class="input" bind:value={to}>
						<option value="">{t('loan.pick')}</option>
						{#each friends as f (f.id)}<option value={f.id}>{f.name}</option>{/each}
					</select>
					<button type="button" class="btn primary" disabled={!to || !stopped || working || s?.blocked} onclick={() => confirm('lend')}>{t('loan.lend')}</button>
				</div>
			{/if}
		{/if}
		{#if error}<p class="err" role="alert">{error}</p>{/if}
	</section>
	<ConfirmDialog bind:open={asking} title={words.title} body={words.body} confirmLabel={words.yes} onconfirm={go} />
{/if}

<style>
	.settings {
		display: grid;
		gap: 10px;
		margin-top: 28px;
	}
	.top,
	.acts {
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		gap: 8px 12px;
	}
	select {
		width: auto;
		min-width: 180px;
		max-width: 100%;
	}
	p {
		margin: 0;
		max-width: 68ch;
	}
	ul {
		margin: 0;
		padding-left: 18px;
		font-size: 13px;
		overflow-wrap: anywhere;
	}
</style>
