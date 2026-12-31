<script lang="ts">
	import { api } from '#lib/api.ts';
	import { relativeTime } from '#lib/format.ts';
	import { t } from '#lib/i18n/index.ts';
	import { isBedrockName, isValidName, layout, playerActions, playerState } from '#lib/minecraft/actions.ts';
	import { localizeReason } from '#lib/minecraft/actionsText.en.ts';
	import type { McActionDef, McPlayers } from '#lib/minecraft/types.ts';
	import type { Instance } from '#lib/types.ts';
	import Dialog from '../Dialog.svelte';
	import ActionForm from './ActionForm.svelte';

	/** La ficha de un jugador: su estado y solo las acciones que tienen sentido para él. El nombre es dato no confiable y siempre se pinta escapado. */
	let { open = $bindable(false), inst, name, data, changed }: { open: boolean; inst: Instance; name: string; data: McPlayers; changed: () => void } = $props();

	let actions = $state<McActionDef[] | null>(null);
	let failed = $state(false);
	/** Sube al pulsar «Reintentar»: el efecto lo lee y vuelve a pedir el catálogo. */
	let retry = $state(0);
	$effect(() => {
		if (!open) return;
		inst.state;
		retry;
		api
			.mcActions(inst.id)
			.then((r) => {
				const l = layout(r.actions, r.prefs);
				actions = [...l.pinned, ...l.rest, ...l.hidden].filter((a, i, all) => all.indexOf(a) === i);
				failed = false;
			})
			.catch(() => {
				actions = [];
				failed = true;
			});
	});

	const st = $derived(playerState(name, data));
	const valid = $derived(isValidName(name));
	const level = $derived(data.op_levels.find((o) => o.name === name)?.level);
	const ban = $derived(data.banned.find((b) => b.name === name));
	const sessions = $derived(data.history.find((h) => h.name === name)?.sessions ?? []);
	const online = $derived(data.online.find((o) => o.name === name));
	const list = $derived(actions && valid ? playerActions(actions, st) : []);
	let picked = $state('');
	const current = $derived(list.find((a) => a.id === picked));
</script>

<Dialog bind:open label={t('mc.sheet.label', { name })}>
	<div class="box">
		<header>
			<h2 class="who">{name}</h2>
			<ul class="chips" aria-label={t('mc.sheet.state')}>
				<li class="chip-s" data-on={st.online}>{st.online ? t('mc.sheet.online') : t('mc.sheet.offline')}</li>
				{#if st.op}<li class="chip-s" data-on="true">{level ? t('mc.sheet.opLevel', { n: level }) : t('mc.sheet.op')}</li>{/if}
				{#if st.whitelisted}<li class="chip-s" data-on="true">{t('mc.sheet.listed')}</li>{/if}
				{#if st.banned}<li class="chip-s" data-bad="true">{t('mc.sheet.banned')}</li>{/if}
			</ul>
		</header>

		{#if !valid}<p class="note bad" role="alert">{t('mc.sheet.badName')}</p>{/if}
		{#if isBedrockName(name)}<p class="note">{t('mc.sheet.bedrock')}</p>{/if}
		{#if ban}<p class="note warn">{t('mc.sheet.banInfo', { reason: ban.reason ? localizeReason(ban.reason) : t('mc.sheet.noReason'), when: ban.at ? relativeTime(ban.at) : '-' })}</p>{/if}
		{#if data.offline_mode}<p class="note warn">{t('mc.pl.offlineMode')}</p>{/if}

		<section aria-labelledby="sheet-v">
			<h3 id="sheet-v">{t('mc.sheet.visits')}</h3>
			{#if sessions.length}
				<ul class="vis">
					{#each sessions as s (s.joined)}
						<li>{t('mc.hist.in', { when: relativeTime(s.joined) })}{#if s.left}<span class="dim">{' · '}{t('mc.hist.left', { when: relativeTime(s.left) })}</span>{/if}{#if s.ended_by === 'server_stopped'}<span class="dim">{' · '}{t('mc.hist.stopped')}</span>{/if}</li>
					{/each}
				</ul>
			{:else}
				<p class="muted">{online?.since ? t('mc.pl.since', { when: relativeTime(online.since) }) : t('mc.sheet.noVisits')}</p>
			{/if}
		</section>

		<section aria-labelledby="sheet-a">
			<h3 id="sheet-a">{t('mc.sheet.actions')}</h3>
			{#if failed}
				<p class="err" role="alert">{t('mc.sheet.noActions')} <button class="btn sm" onclick={() => ((actions = null), (failed = false), retry++)}>{t('common.retry')}</button></p>
			{:else if !actions}
				<div class="skeleton" style="height:90px"></div>
			{:else if list.length === 0}
				<p class="muted">{t('mc.sheet.none')}</p>
			{:else}
				<div class="acts" role="group" aria-labelledby="sheet-a">
					{#each list as a (a.id)}
						<button type="button" class="chip" aria-pressed={picked === a.id} onclick={() => (picked = a.id)}>{a.title}</button>
					{/each}
				</div>
				<div class="inner">
					{#if current}
						{#key current.id}<ActionForm {inst} action={current} players={data} fixed={{ player: name }} compact ran={changed} />{/key}
					{:else}
						<p class="muted">{t('sheet.pick')}</p>
					{/if}
				</div>
			{/if}
		</section>

		<div class="row"><button class="btn" type="button" onclick={() => (open = false)}>{t('common.close')}</button></div>
	</div>
</Dialog>

<style>
	/* Alto fijo: elegir otra acción no cambia el tamaño del panel. */
	.box {
		display: grid;
		align-content: start;
		gap: 16px;
		padding: 22px;
		width: 100%;
		height: min(760px, calc(100dvh - 42px));
		overflow-y: auto;
		overscroll-behavior: none;
	}
	header {
		display: grid;
		gap: 8px;
	}
	.who {
		font-size: 22px;
		font-weight: 500;
		letter-spacing: -0.01em;
		overflow-wrap: anywhere;
		margin: 0;
	}
	.chips {
		display: flex;
		flex-wrap: wrap;
		gap: 6px;
	}
	.chip-s {
		font-size: 12px;
		padding: 2px 9px;
		border: 1px solid var(--rule);
		border-radius: 10px;
		color: var(--muted);
	}
	.chip-s[data-on='true'] {
		color: var(--text);
		border-color: var(--edge);
	}
	.chip-s[data-bad='true'] {
		color: var(--bad-text);
		border-color: color-mix(in srgb, var(--bad) 50%, transparent);
	}
	h3 {
		font-size: 13px;
		font-weight: 500;
		color: var(--muted);
		margin: 0 0 8px;
	}
	.vis {
		max-height: 64px;
		overflow-y: auto;
		display: grid;
		gap: 4px;
		font-size: 13px;
	}
	.acts {
		display: flex;
		flex-wrap: wrap;
		gap: 6px;
		margin-bottom: 10px;
	}
	.inner {
		height: 400px;
		padding: 12px;
		border: 1px solid var(--rule);
		border-radius: var(--r-tile);
		background: var(--well);
	}
	.row {
		display: flex;
		justify-content: flex-end;
	}
</style>
