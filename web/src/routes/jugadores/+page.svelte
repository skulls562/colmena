<script lang="ts">
	// Los jugadores de todos los servidores de Minecraft. La ficha y sus acciones son las de la pestaña de cada servidor.
	import { onMount } from 'svelte';
	import PlayerSheet from '#lib/components/mc/PlayerSheet.svelte';
	import RunConfirm from '#lib/components/mc/RunConfirm.svelte';
	import PlayerHead from '#lib/components/PlayerHead.svelte';
	import SectionPage from '#lib/components/SectionPage.svelte';
	import WorldThumb from '#lib/components/WorldThumb.svelte';
	import { api } from '#lib/api.ts';
	import { sortInstances } from '#lib/filters.ts';
	import { t } from '#lib/i18n/index.ts';
	import type { McPlayers } from '#lib/minecraft/types.ts';
	import { playerRows, serversFor } from '#lib/sections.ts';
	import { errorMessage, instances } from '#lib/stores.svelte.ts';

	const list = $derived(sortInstances(serversFor(instances.list, 'players')));
	const ids = $derived(list.map((i) => i.id).sort().join());

	let only = $state('');
	const shown = $derived(only && list.some((i) => i.id === only) ? list.filter((i) => i.id === only) : list);

	let data = $state<Record<string, McPlayers>>({});
	let errors = $state<Record<string, string>>({});
	async function load(id: string) {
		try {
			data[id] = await api.mcPlayers(id);
			delete errors[id];
		} catch (e) {
			errors[id] = errorMessage(e);
		}
	}
	const loadAll = () => {
		for (const id of ids.split(',').filter(Boolean)) void load(id);
	};
	$effect(loadAll);
	onMount(() => {
		const timer = setInterval(() => document.visibilityState === 'visible' && loadAll(), 10000);
		return () => clearInterval(timer);
	});

	let sheet = $state({ open: false, id: '', name: '' });
	const sheetInst = $derived(list.find((i) => i.id === sheet.id));
</script>

<SectionPage title={t('tab.players')} icon="cabeza" count={list.length} empty={t('sec.players.empty')}>
	{#if list.length > 1}
		<select class="input" bind:value={only} aria-label={t('sec.players.filter')}>
			<option value="">{t('sec.players.all')}</option>
			{#each list as i (i.id)}<option value={i.id}>{i.name}</option>{/each}
		</select>
	{/if}
	{#each shown as i (i.id)}
		{@const players = data[i.id]}
		{@const rows = players ? playerRows(players) : []}
		<section aria-labelledby="pl-{i.id}">
			<div class="head">
				<WorldThumb instance={i} />
				<span class="txt">
					<h2 id="pl-{i.id}">{i.name}</h2>
					{#if players}<span class="muted">{t('sec.players.online', { n: players.count.online })}</span>{/if}
				</span>
				<a class="btn sm" href="/i/{i.id}?tab=jugadores" aria-label={t('sec.players.manageFor', { name: i.name })}>{t('sec.players.manage')}</a>
			</div>
			<!-- Un fallo puntual no borra lo que ya se sabía: el aviso va encima de la lista. -->
			{#if errors[i.id]}
				<p class="note bad" role="alert">{errors[i.id]} <button type="button" class="btn sm" onclick={() => load(i.id)}>{t('common.retry')}</button></p>
			{/if}
			{#if !players}
				{#if !errors[i.id]}<div class="skeleton" style="height:60px" aria-busy="true"></div>{/if}
			{:else if !rows.length}
				<p class="muted">{t('sec.players.none')}</p>
			{:else}
				<ul>
					{#each rows as p (p.name)}
						<li>
							<PlayerHead name={p.name} />
							<span class="txt">
								<strong>{p.name}</strong>
								<span class="muted">
									{[p.online ? t('mc.sheet.online') : t('mc.sheet.offline'), p.op && t('mc.sheet.op'), p.listed && t('mc.sheet.listed'), p.banned && t('mc.sheet.banned')].filter(Boolean).join(' · ')}
								</span>
							</span>
							<button type="button" class="btn sm" aria-label={t('mc.pl.sheetFor', { name: p.name })} onclick={() => (sheet = { open: true, id: i.id, name: p.name })}>{t('mc.pl.sheet')}</button>
						</li>
					{/each}
				</ul>
			{/if}
		</section>
	{/each}
</SectionPage>

{#if sheetInst && data[sheet.id]}
	<PlayerSheet bind:open={sheet.open} inst={sheetInst} name={sheet.name} data={data[sheet.id]!} changed={() => load(sheet.id)} />
{/if}
<RunConfirm />

<style>
	section {
		display: grid;
		grid-template-columns: minmax(0, 1fr);
		gap: 10px;
		padding: 12px;
		border: 2px solid var(--edge);
		border-radius: var(--r-card);
		background: var(--card);
	}
	.head,
	li {
		display: flex;
		align-items: center;
		gap: 12px;
	}
	.head {
		flex-wrap: wrap;
	}
	h2 {
		margin: 0;
		font-size: 20px;
	}
	.txt {
		display: grid;
		flex: 1;
		min-width: 0;
		overflow-wrap: anywhere;
		font-size: 13px;
	}
	.head .txt {
		flex-basis: 120px;
	}
	strong {
		font-size: 15px;
	}
	ul {
		margin: 0;
		padding: 0;
		list-style: none;
	}
	li {
		padding: 8px 0;
		border-top: 1px solid var(--rule);
	}
	p {
		margin: 0;
	}
</style>
