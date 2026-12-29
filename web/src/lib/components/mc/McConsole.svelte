<script lang="ts">
	import ArrowLineDown from 'phosphor-svelte/lib/ArrowLineDown';
	import Copy from 'phosphor-svelte/lib/Copy';
	import Pause from 'phosphor-svelte/lib/Pause';
	import Play from 'phosphor-svelte/lib/Play';
	import { onDestroy, onMount, tick } from 'svelte';
	import { api } from '#lib/api.ts';
	import { filterLines, isNearBottom, MAX_BUFFER, tailWindow, type MinLevel } from '#lib/consoleLogic.ts';
	import { formatClock, pushCapped } from '#lib/format.ts';
	import { getLocale, t, tSystemLine, type MessageKey } from '#lib/i18n/index.ts';
	import { onAccessEvent } from '#lib/minecraft/accessAlerts.svelte.ts';
	import { displayText, groupLines } from '#lib/minecraft/grouping.ts';
	import { setRestartOp } from '#lib/minecraft/restartState.svelte.ts';
	import { createMatcher, splitByRanges } from '#lib/search.ts';
	import { can, patchLocal, toast } from '#lib/stores.svelte.ts';
	import type { ConnectionStatus, ConsoleConnection, Instance, LogLine, ServerMessage } from '#lib/types.ts';
	import IncidentsPanel from './IncidentsPanel.svelte';
	import McActionsPanel from './McActionsPanel.svelte';

	let { inst }: { inst: Instance } = $props();

	let lines = $state<LogLine[]>([]);
	let status = $state<ConnectionStatus>('connecting');
	let paused = $state<LogLine[] | null>(null);
	let stick = $state(true);
	let unseen = $state(0);
	let query = $state('');
	let level = $state<MinLevel>('info');
	let view = $state<'log' | 'easy'>('log');
	let command = $state('');

	let scroller: HTMLDivElement | undefined = $state();
	let conn: ConsoleConnection | null = null;
	let queue: LogLine[] = [];
	let nextId = 0;
	let flushTimer: ReturnType<typeof setInterval>;

	const source = $derived(paused ?? lines);
	const matcher = $derived(createMatcher(query, { caseSensitive: false, regex: false }));
	const filtered = $derived(filterLines(source, level, matcher));
	const groups = $derived(tailWindow(groupLines(filtered), 800));
	const running = $derived(inst.state === 'running');
	const canSend = $derived(can.act(inst, 'console') && running && status === 'open');

	function handle(m: ServerMessage) {
		if (m.type === 'line') queue.push({ id: nextId++, ts: m.ts, level: m.level, text: m.level === 'system' ? tSystemLine(m.text) : m.text });
		else if (m.type === 'error') toast(m.message, 'error');
		else if (m.type === 'access') onAccessEvent(inst.id, m.access);
		else if (m.type === 'restart') setRestartOp(inst.id, m.restart);
		else if (m.type === 'state') patchLocal(inst.id, { state: m.state });
		else if (m.type === 'metrics') patchLocal(inst.id, { cpu: m.cpu, ram_mb: m.ram_mb, ram_max_mb: m.ram_max_mb, players: m.players, players_max: m.players_max });
	}
	function flush() {
		if (!queue.length) return;
		let next = lines;
		for (const l of queue) next = pushCapped(next, l, MAX_BUFFER);
		if (!stick || paused) unseen += queue.length;
		queue = [];
		lines = next;
	}
	async function toEnd() {
		await tick();
		if (scroller) scroller.scrollTop = scroller.scrollHeight;
	}
	// Depende de la lista entera, no de su tamaño: con el búfer lleno o líneas repetidas el número no cambia.
	$effect(() => {
		groups;
		if (stick && !paused) toEnd();
	});
	// Al volver a la pestaña (estaba oculta, sin altura) vuelve al final si seguía la consola.
	$effect(() => {
		if (!scroller) return;
		const watch = new ResizeObserver(() => stick && !paused && toEnd());
		watch.observe(scroller);
		return () => watch.disconnect();
	});
	function onScroll() {
		if (!scroller) return;
		stick = isNearBottom(scroller.scrollHeight, scroller.scrollTop, scroller.clientHeight);
		if (stick) unseen = 0;
	}
	function togglePause() {
		if (paused) {
			paused = null;
			unseen = 0;
			stick = true;
			toEnd();
		} else paused = lines;
	}
	async function copy() {
		try {
			await navigator.clipboard.writeText(filtered.map((l) => `${formatClock(l.ts)} ${l.text}`).join('\n'));
			toast(t('console.copied', { n: filtered.length }));
		} catch {
			toast(t('console.copyFail'), 'error');
		}
	}

	onMount(() => {
		conn = api.openConsole(inst.id, { onMessage: handle, onStatus: (s) => (status = s) });
		flushTimer = setInterval(flush, 120);
	});
	onDestroy(() => {
		conn?.close();
		clearInterval(flushTimer);
	});

	function sendRaw() {
		const text = command.trim();
		if (!text || !canSend) return;
		conn?.send(text);
		command = '';
	}
	const levelOpts: { v: MinLevel; k: MessageKey }[] = [
		{ v: 'info', k: 'mc.console.levelNormal' },
		{ v: 'warn', k: 'mc.console.levelWarn' },
		{ v: 'all', k: 'mc.console.levelAll' }
	];
	const tag = (l: string) => (l === 'warn' ? (getLocale() === 'en' ? 'WARN' : 'AVISO') : l === 'error' ? 'ERROR' : '');
</script>

<div class="conwrap">
<IncidentsPanel {inst} variant="strip" />
<div class="views" role="group" aria-label={t('console.tab')}>
	<button type="button" class="chip" aria-pressed={view === 'log'} onclick={() => (view = 'log')}>{t('console.tab')}</button>
	<button type="button" class="chip" aria-pressed={view === 'easy'} onclick={() => (view = 'easy')}>{t('console.easyTab')}</button>
</div>
<div class="con" hidden={view !== 'log'}>
	<section class="log card" aria-label={t('mc.console.log')}>
		<div class="bar" role="toolbar" aria-label={t('console.tools')}>
			<input class="input" type="search" bind:value={query} placeholder={t('mc.console.search')} aria-label={t('mc.console.search')} autocomplete="off" spellcheck="false" />
			<div class="seg" role="group" aria-label={t('console.level')}>
				{#each levelOpts as o (o.v)}
					<button class="btn sm" class:on={level === o.v} aria-pressed={level === o.v} onclick={() => (level = o.v)}>{t(o.k)}</button>
				{/each}
			</div>
			<div class="end">
				<button class="btn sm icon ghost" onclick={copy} aria-label={t('console.copy')} title={t('console.copy')}><Copy size={16} /></button>
				<button class="btn sm ghost" aria-pressed={!!paused} onclick={togglePause}>{#if paused}<Play size={16} weight="fill" />{t('console.resume')}{:else}<Pause size={16} />{t('mc.console.pause')}{/if}</button>
			</div>
		</div>

		<div class="logwrap">
			<!-- svelte-ignore a11y_no_noninteractive_tabindex -->
			<div class="lines mono" bind:this={scroller} onscroll={onScroll} role="log" aria-live="off" aria-label={t('mc.console.log')} tabindex="0">
				{#if status === 'connecting' && !groups.length}
					<div class="ph" aria-busy="true">{#each [60, 82, 45, 70] as w}<div class="skeleton" style="width:{w}%;height:14px"></div>{/each}</div>
				{:else if !groups.length}
					<p class="empty dim">
						{#if query || level !== 'info'}{t('console.noMatch')}{:else if running}{t('mc.console.waiting')}{:else}{t('mc.console.stopped')}{/if}
					</p>
				{/if}
				{#each groups as g (g.id)}
					<div class="ln" data-level={g.first.level}>
						<span class="ts">{formatClock(g.first.ts)}</span>
						<span class="tx">
							{#if tag(g.first.level)}<span class="tag">{tag(g.first.level)}</span>{/if}
							{#each splitByRanges(displayText(g.first.text), matcher.ranges(displayText(g.first.text))) as p}{#if p.hit}<mark>{p.text}</mark>{:else}{p.text}{/if}{/each}
						</span>
						{#if g.count > 1}<span class="rep" title={t('mc.console.repeated', { n: g.count })} aria-label={t('mc.console.repeated', { n: g.count })}>×{g.count}</span>{/if}
					</div>
				{/each}
			</div>
			{#if !stick && !paused}
				<button class="btn sm jump" onclick={() => { stick = true; unseen = 0; toEnd(); }}><ArrowLineDown size={16} />{unseen > 0 ? t('console.jump', { n: unseen }) : t('console.toEnd')}</button>
			{/if}
		</div>
		{#if paused}<p class="note pausednote" role="status">{t('console.pausedNote')}</p>{/if}
		<form class="raw" onsubmit={(e) => { e.preventDefault(); sendRaw(); }}>
			<span class="prompt mono" aria-hidden="true">&gt;</span>
			<input class="input mono" bind:value={command} disabled={!canSend} aria-label={t('console.command')} placeholder={canSend ? t('console.commandHint') : t('console.notRunning')} autocomplete="off" autocapitalize="off" spellcheck="false" />
			<button class="btn sm primary" type="submit" disabled={!canSend || !command.trim()}>{t('console.send')}</button>
		</form>
		<div class="foot dim"><span>{status === 'open' ? t('console.connected') : status === 'closed' ? t('console.closed') : t('console.reconnecting')}</span><span class="mono">{t('mc.console.shown', { n: groups.length })}</span></div>
	</section>
</div>
{#if view === 'easy'}<McActionsPanel {inst} />{/if}
</div>

<style>
	.conwrap {
		display: grid;
		gap: 16px;
	}
	.con[hidden] {
		display: none;
	}
	.con {
		display: grid;
		grid-template-columns: minmax(0, 1fr);
	}
	.views {
		display: flex;
		gap: 6px;
	}
	/* Refero 3e257a00-4df3-4d5e-8064-68d8835a8e8f – Lovable «Logs» (patrón, no código): barra con búsqueda y filtros arriba, filas
	   con marca de nivel discreta, contador «N registros» al pie. Se reduce el color: solo avisos y errores tienen tono. */
	.log {
		display: grid;
		align-content: start;
		min-width: 0;
		overflow: hidden;
	}
	.bar {
		display: flex;
		flex-wrap: wrap;
		gap: 8px;
		align-items: center;
		padding: 10px;
		border-bottom: 1px solid var(--rule);
	}
	.bar .input {
		flex: 1 1 160px;
		min-width: 0;
	}
	.end {
		margin-left: auto;
		display: flex;
		gap: 4px;
	}
	.logwrap {
		position: relative;
	}
	.lines {
		height: min(58vh, 560px);
		min-height: 320px;
		overflow-y: auto;
		padding: 8px 0;
		font-size: 12.5px;
		line-height: 1.6;
	}
	.ln {
		display: grid;
		grid-template-columns: 64px minmax(0, 1fr) auto;
		gap: 10px;
		padding: 1px 14px;
		border-left: 2px solid transparent;
		color: var(--text);
	}
	.ln:hover {
		background: color-mix(in srgb, var(--text) 2.5%, transparent);
	}
	.ts {
		color: var(--dim);
	}
	.tx {
		overflow-wrap: anywhere;
		white-space: pre-wrap;
	}
	.ln[data-level='debug'] {
		color: var(--dim);
	}
	.ln[data-level='warn'] {
		border-left-color: color-mix(in srgb, var(--warn-text) 55%, transparent);
		color: var(--warn-text);
	}
	.ln[data-level='error'] {
		border-left-color: color-mix(in srgb, var(--bad) 60%, transparent);
		color: var(--bad-text);
	}
	.ln[data-level='chat'] {
		color: var(--text);
	}
	.ln[data-level='command'] {
		color: var(--accent-text);
	}
	.ln[data-level='system'] {
		color: var(--dim);
		font-style: italic;
	}
	.tag {
		font-size: 10.5px;
		letter-spacing: 0.04em;
		margin-right: 6px;
		padding: 0 5px;
		border-radius: 3px;
		border: 1px solid currentColor;
		opacity: 0.8;
	}
	.rep {
		align-self: start;
		font-size: 11.5px;
		color: var(--muted);
		background: var(--control);
		border: 1px solid var(--rule);
		border-radius: 10px;
		padding: 0 7px;
	}
	mark {
		background: color-mix(in srgb, var(--accent) 35%, transparent);
		color: inherit;
		border-radius: 2px;
	}
	.ph {
		display: grid;
		gap: 8px;
		padding: 14px;
	}
	.empty {
		padding: 18px 16px;
		font-family: var(--font);
		font-size: 14px;
	}
	.jump {
		position: absolute;
		right: 14px;
		bottom: 12px;
	}
	.pausednote {
		margin: 0 10px 10px;
	}
	.foot {
		display: flex;
		justify-content: space-between;
		padding: 8px 14px;
		border-top: 1px solid var(--rule);
		font-size: 12px;
	}
	.raw {
		display: grid;
		grid-template-columns: auto 1fr auto;
		gap: 6px;
		align-items: center;
		padding: 8px 14px;
		border-top: 1px solid var(--rule);
	}
	.prompt {
		color: var(--dim);
	}
</style>
