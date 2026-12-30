<script lang="ts">
	import Help from '../Help.svelte';
	import { onMount } from 'svelte';
	import McAskSwitch from './McAskSwitch.svelte';
	import { api } from '#lib/api.ts';
	import { relativeTime } from '#lib/format.ts';
	import { t, type MessageKey } from '#lib/i18n/index.ts';
	import { isReason, isValidName, normalizeName, REASONS } from '#lib/minecraft/actions.ts';
	import { localizeReason } from '#lib/minecraft/actionsText.en.ts';
	import { runAction } from '#lib/minecraft/runflow.svelte.ts';
	import { isSoon } from '#lib/minecraft/soon.ts';
	import type { McPlayers } from '#lib/minecraft/types.ts';
	import { can, errorMessage } from '#lib/stores.svelte.ts';
	import type { Instance } from '#lib/types.ts';
	import ComingSoon from '../ComingSoon.svelte';
	import EmptyState from '../EmptyState.svelte';
	import PlayerSheet from './PlayerSheet.svelte';

	let { inst }: { inst: Instance } = $props();
	type View = 'online' | 'ops' | 'whitelist' | 'banned' | 'history';
	const VIEWS: View[] = ['online', 'ops', 'whitelist', 'banned', 'history'];

	let data = $state<McPlayers | null>(null);
	let error = $state<string | null>(null);
	let soon = $state(false);
	let view = $state<View>('online');
	let name = $state('');
	let reason = $state('');
	let nameErr = $state(false);
	let friend = $state('');
	let role = $state<'player' | 'op'>('player');
	let friendErr = $state(false);
	let sheet = $state<{ open: boolean; name: string }>({ open: false, name: '' });

	const running = $derived(inst.state === 'running');
	const canAct = $derived(can.act(inst, 'players') && running);

	async function load() {
		try {
			data = await api.mcPlayers(inst.id);
			error = null;
		} catch (e) {
			if (isSoon(e)) soon = true;
			else error = errorMessage(e);
		}
	}
	onMount(() => {
		const timer = setInterval(() => !soon && document.visibilityState === 'visible' && load(), 8000);
		return () => clearInterval(timer);
	});
	$effect(() => {
		inst.state;
		load();
	});

	async function go(action: string, params: Record<string, string>, title: string) {
		const ok = await runAction(inst.id, action, params, title);
		if (ok) load();
		return ok;
	}
	/** Un solo alta: a la lista blanca y, si toca, operador. */
	async function addFriend() {
		const player = normalizeName(friend);
		friendErr = !isValidName(player);
		if (friendErr) return;
		// Primero la que pide confirmación: cancelarla no debe dejar al jugador en la lista blanca.
		if (role === 'op' && !(await go('op', { player }, t('mc.add.op', { name: player })))) return;
		if (!(await go('whitelist_add', { player }, t('mc.add.whitelist_add', { name: player })))) return;
		friend = '';
		role = 'player';
	}
	async function add(action: 'ban') {
		const player = normalizeName(name);
		if (!isValidName(player)) {
			nameErr = true;
			return;
		}
		nameErr = false;
		const params = { player, ...(action === 'ban' && isReason(reason) ? { reason } : {}) };
		if (await go(action, params, t(`mc.add.${action}` as MessageKey, { name: player }))) {
			name = '';
			reason = '';
		}
	}
	const open = (n: string) => (sheet = { open: true, name: n });
	const count = (v: View) => (!data ? 0 : v === 'online' ? data.online.length : v === 'ops' ? data.ops.length : v === 'whitelist' ? data.whitelist.length : v === 'banned' ? data.banned.length : data.history.length);
	const removal = { ops: 'deop', whitelist: 'whitelist_remove', banned: 'pardon' } as const;
	const removeLabel = { ops: 'mc.pl.deop', whitelist: 'mc.pl.remove', banned: 'mc.act.pardon' } as const;
</script>

{#if soon}
	<ComingSoon title={t('mc.pl.soonTitle')} body={t('mc.pl.soonBody')} />
{:else if error && !data}
	<EmptyState tone="error" title={t('mc.pl.errorTitle')} body={error}><button class="btn" onclick={load}>{t('common.retry')}</button></EmptyState>
{:else}
	<div class="pl">
		<McAskSwitch {inst} />
		{#if data}
			<p class="head" role="status">
				<strong class="mono">{data.count.online}{data.count.max ? ` / ${data.count.max}` : ''}</strong>
				<span class="muted">{t('mc.pl.countLabel')}</span>
				{#if running}<span class="dim small">{data.count.source === 'ping' ? t('mc.pl.srcPing') : t('mc.pl.srcConsole')}</span>{/if}
			</p>
			{#if data.offline_mode}<p class="note warn">{t('mc.pl.offlineMode')}</p>{/if}
			{#if data.problems.length}<p class="note warn">{t('mc.pl.problems', { files: data.problems.join(', ') })}</p>{/if}
		{/if}

		{#if data}
			<section class="friend" aria-labelledby="fr-h">
				<strong id="fr-h">{t('mc.pl.friendH')}</strong>
				<form class="add" onsubmit={(e) => { e.preventDefault(); addFriend(); }}>
					<div class="field">
						<label for="fr-name">{t('mc.pl.friendName')}</label>
						<input id="fr-name" class="input" list="pl-known" bind:value={friend} oninput={() => (friendErr = false)} aria-invalid={friendErr ? 'true' : undefined} aria-describedby={friendErr ? 'fr-name-e' : undefined} placeholder={t('mc.console.playerPh')} maxlength="20" autocomplete="off" autocapitalize="off" spellcheck="false" />
						{#if friendErr}<p class="err" id="fr-name-e" role="alert">{t('mc.err.player')}</p>{/if}
					</div>
					<div class="field">
						<label for="fr-role">{t('mc.pl.friendRole')}</label>
						<select id="fr-role" class="input" bind:value={role}>
							<option value="player">{t('mc.pl.rolePlayer')}</option>
							<option value="op">{t('mc.pl.roleOp')}</option>
						</select>
					</div>
					<button class="btn primary" type="submit" disabled={!canAct}>{t('mc.pl.addBtn')}</button>
				</form>
				<datalist id="pl-known">{#each data.known.filter(isValidName) as n (n)}<option value={n}></option>{/each}</datalist>
				{#if !running}<p class="note">{t('mc.pl.needRunning')}</p>{:else if !can.act(inst, 'players')}<p class="note">{t('console.viewerOnly')}</p>{/if}
				{#if !data.whitelist_enabled}<p class="hint">{t('mc.pl.friendOpen')}</p>{/if}
				{#if can.machine}<p class="hint"><a href="/admin?seccion=usuarios">{t('mc.pl.panelUsers')}</a></p>{/if}
			</section>
		{/if}

		<div class="seg" role="tablist" aria-label={t('mc.nav.jugadores')}>
			{#each VIEWS as v (v)}
				<button class="btn" class:on={view === v} role="tab" aria-selected={view === v} onclick={() => (view = v)}>{t(`mc.pl.${v}` as MessageKey)}<span class="mono n">{count(v)}</span></button>
			{/each}
		</div>

		{#if !data}
			<div class="skeleton" style="height:180px"></div>
		{:else if view === 'online'}
			{#if !running}
				<EmptyState title={t('mc.pl.offTitle')} body={t('mc.pl.offBody')} />
			{:else if data.online.length === 0}
				<EmptyState title={t('mc.pl.nobodyTitle')} body={t('mc.pl.nobodyBody')} />
			{:else}
				<ul class="rows">
					{#each data.online as p (p.name)}
						<li class="row">
							<div class="who"><strong>{p.name}</strong><span class="dim small">{p.since ? t('mc.pl.since', { when: relativeTime(p.since) }) : t('mc.pl.sinceUnknown')}{#if data.ops.includes(p.name)}{' · '}{t('mc.sheet.op')}{/if}</span></div>
							<button class="btn sm" onclick={() => open(p.name)} aria-label={t('mc.pl.sheetFor', { name: p.name })}>{t('mc.pl.sheet')}</button>
						</li>
					{/each}
				</ul>
			{/if}
		{:else if view === 'history'}
			{#if data.history.length === 0}
				<EmptyState title={t('mc.hist.emptyTitle')} body={t('mc.hist.emptyBody')} />
			{:else}
				<ul class="rows">
					{#each data.history as h (h.name)}
						{@const last = h.sessions[0]}
						<li class="row hist">
							<details>
								<summary>
									<span class="who"><strong>{h.name}</strong><span class="dim small">{last ? (last.left ? t('mc.hist.lastLeft', { when: relativeTime(last.left) }) : t('mc.hist.here', { when: relativeTime(last.joined) })) : ''}</span></span>
									<span class="dim small">{t('mc.hist.visits', { n: h.sessions.length })}</span>
								</summary>
								<ul class="vis">
									{#each h.sessions as s (s.joined)}
										<li>{t('mc.hist.in', { when: relativeTime(s.joined) })}{#if s.left}<span class="dim">{' · '}{t('mc.hist.left', { when: relativeTime(s.left) })}</span>{/if}{#if s.ended_by === 'server_stopped'}<span class="dim">{' · '}{t('mc.hist.stopped')}</span>{/if}</li>
									{/each}
								</ul>
								<button class="btn sm" onclick={() => open(h.name)}>{t('mc.pl.sheet')}</button>
							</details>
						</li>
					{/each}
				</ul>
			{/if}
		{:else}
			{#if view === 'whitelist'}
				<div class="toggle">
					<div>
						<div class="shead"><strong>{data.whitelist_enabled ? t('mc.pl.wlOn') : t('mc.pl.wlOff')}</strong><Help topic={t('mc.pl.whitelist')} text={t('mc.pl.wlHelp')} /></div>
					</div>
					<button class="btn sm" disabled={!canAct} onclick={() => go('whitelist_toggle', { state: data!.whitelist_enabled ? 'off' : 'on' }, t('mc.act.whitelist_toggle'))}>{data.whitelist_enabled ? t('mc.pl.wlTurnOff') : t('mc.pl.wlTurnOn')}</button>
				</div>
			{/if}
			{@const list = view === 'ops' ? data.ops : view === 'whitelist' ? data.whitelist : data.banned.map((b) => b.name)}
			{#if view === 'banned'}
				<form class="add" onsubmit={(e) => { e.preventDefault(); add('ban'); }}>
					<div class="field">
						<label for="pl-name">{t('mc.pl.add.banned')}</label>
						<input id="pl-name" class="input" list="pl-known" bind:value={name} oninput={() => (nameErr = false)} aria-invalid={nameErr ? 'true' : undefined} aria-describedby={nameErr ? 'pl-name-e' : undefined} placeholder={t('mc.console.playerPh')} maxlength="20" autocomplete="off" autocapitalize="off" spellcheck="false" />
						{#if nameErr}<p class="err" id="pl-name-e" role="alert">{t('mc.err.player')}</p>{/if}
					</div>
					<div class="field">
						<label for="pl-reason">{t('mc.pl.reason')}</label>
						<select id="pl-reason" class="input" bind:value={reason}>
							<option value="">{t('mc.param.noReason')}</option>
							{#each REASONS as r (r)}<option value={r}>{localizeReason(r)}</option>{/each}
						</select>
					</div>
					<button class="btn" type="submit" disabled={!canAct}>{t('mc.pl.addBtn')}</button>
				</form>
			{/if}
			{#if list.length === 0}
				<EmptyState title={t(`mc.pl.empty.${view}` as MessageKey)} />
			{:else}
				<ul class="rows">
					{#each list as n (n)}
						{@const ban = data.banned.find((b) => b.name === n)}
						<li class="row">
							<div class="who">
								<button class="link" onclick={() => open(n)} aria-label={t('mc.pl.sheetFor', { name: n })}><strong>{n}</strong></button>
								{#if view === 'banned' && ban}<span class="dim small">{ban.reason ? localizeReason(ban.reason) : t('mc.sheet.noReason')}{ban.at ? ` · ${relativeTime(ban.at)}` : ''}</span>{/if}
								{#if view === 'ops'}<span class="dim small">{t('mc.sheet.opLevel', { n: data.op_levels.find((o) => o.name === n)?.level ?? 4 })}</span>{/if}
							</div>
							<button class="btn sm" disabled={!canAct || !isValidName(n)} onclick={() => go(removal[view as 'ops' | 'whitelist' | 'banned'], { player: n }, t(removeLabel[view as 'ops' | 'whitelist' | 'banned']))}>{t(removeLabel[view as 'ops' | 'whitelist' | 'banned'])}</button>
						</li>
					{/each}
				</ul>
			{/if}
		{/if}
	</div>
{/if}

{#if data}<PlayerSheet bind:open={sheet.open} {inst} name={sheet.name} {data} changed={load} />{/if}

<style>
	.pl {
		display: grid;
		gap: 16px;
		max-width: 760px;
	}
	.head {
		display: flex;
		align-items: baseline;
		gap: 8px;
		flex-wrap: wrap;
		margin: 0;
	}
	.head strong {
		font-size: 24px;
		font-weight: 500;
	}
	.seg {
		flex-wrap: wrap;
	}
	.n {
		margin-left: 8px;
		color: var(--dim);
		font-size: 12px;
	}
	.rows {
		border: 1px solid var(--rule);
		border-radius: var(--r-tile);
		background: var(--well);
		overflow: hidden;
	}
	.row {
		display: flex;
		align-items: center;
		justify-content: space-between;
		gap: 12px;
		padding: 10px 14px;
		border-bottom: 1px solid var(--rule);
		min-height: 56px;
	}
	.row:last-child {
		border-bottom: 0;
	}
	.row.hist {
		display: block;
		padding: 0;
	}
	.row.hist details {
		padding: 0 14px 10px;
	}
	.row.hist summary {
		display: flex;
		justify-content: space-between;
		align-items: center;
		gap: 12px;
		min-height: 56px;
		cursor: pointer;
	}
	.vis {
		display: grid;
		gap: 4px;
		margin: 0 0 10px;
		font-size: 13px;
	}
	.who {
		display: grid;
		gap: 2px;
		min-width: 0;
	}
	.who strong {
		font-weight: 500;
		overflow-wrap: anywhere;
	}
	.link {
		background: none;
		border: 0;
		padding: 0;
		color: var(--text);
		text-align: left;
		cursor: pointer;
		min-height: 24px;
	}
	.link:hover strong {
		text-decoration: underline;
	}
	.small {
		font-size: 13px;
	}
	.add {
		display: flex;
		gap: 12px;
		align-items: end;
		flex-wrap: wrap;
	}
	.add .field {
		flex: 1 1 200px;
	}
	.friend {
		display: grid;
		gap: 8px;
		padding: 12px 14px;
		border: 1px solid var(--rule);
		border-radius: var(--r-tile);
		background: var(--well);
	}
	.friend strong {
		font-weight: 500;
		font-size: 14px;
	}
	.toggle {
		display: flex;
		justify-content: space-between;
		align-items: center;
		gap: 16px;
		padding: 12px 14px;
		border: 1px solid var(--rule);
		border-radius: var(--r-tile);
		background: var(--well);
	}
	.toggle strong {
		font-weight: 500;
		font-size: 14px;
	}
</style>
