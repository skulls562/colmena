<script lang="ts">
	import ArrowLineDown from 'phosphor-svelte/lib/ArrowLineDown';
	import ChartLine from 'phosphor-svelte/lib/ChartLine';
	import Copy from 'phosphor-svelte/lib/Copy';
	import Broom from 'phosphor-svelte/lib/Broom';
	import { onDestroy, onMount, tick } from 'svelte';
	import { api } from '#lib/api.ts';
	import { countLevels, filterLines, isNearBottom, LIVE_TTL_MS, MAX_BUFFER, summarizeNew, tailWindow, type MinLevel } from '#lib/consoleLogic.ts';
	import { formatClock, formatMb, pushCapped } from '#lib/format.ts';
	import { t, tSystemLine } from '#lib/i18n/index.ts';
	import { createMatcher, splitByRanges } from '#lib/search.ts';
	import { goto } from '$app/navigation';
	import { can, instances, patchLocal, toast } from '#lib/stores.svelte.ts';
	import type { CloseReason, ConnectionStatus, ConsoleConnection, InstanceState, LogLine, ServerMessage } from '#lib/types.ts';
	import LineChart from './LineChart.svelte';

	let { id, state: instState, ramMax }: { id: string; state: InstanceState; ramMax: number } = $props();

	let lines = $state<LogLine[]>([]);
	let snapshot = $state<LogLine[] | null>(null); // no nulo = vista pausada
	let expired = $state(false);
	let status = $state<ConnectionStatus>('connecting');
	let stick = $state(true);
	let unseen = $state(0);
	let split = $state(false);
	let query = $state('');
	let caseSensitive = $state(false);
	let useRegex = $state(false);
	let minLevel = $state<MinLevel>('all');
	let command = $state('');
	let history: string[] = [];
	let historyPos = -1;
	let announce = $state('');
	let samples = $state<{ t: number; cpu: number; ram: number }[]>([]);

	let scroller: HTMLDivElement;
	let conn: ConsoleConnection | null = null;
	let queue: LogLine[] = [];
	let nextId = 0;
	let flushTimer: ReturnType<typeof setInterval>;
	let announceTimer: ReturnType<typeof setInterval>;
	let expireTimer: ReturnType<typeof setTimeout> | undefined;
	let announced = 0;

	const live = $derived(snapshot === null);
	const matcher = $derived(createMatcher(query, { caseSensitive, regex: useRegex }));
	const source = $derived(snapshot ?? lines);
	const filtered = $derived(filterLines(source, minLevel, matcher));
	const shown = $derived(tailWindow(filtered));
	const levels = $derived(countLevels(source));
	const canSend = $derived(can.act(instances.list.find((i) => i.id === id), 'console') && instState === 'running' && status === 'open');

	function handle(m: ServerMessage) {
		if (m.type === 'line') queue.push({ id: nextId++, ts: m.ts, level: m.level, text: m.level === 'system' ? tSystemLine(m.text) : m.text });
		else if (m.type === 'error') toast(m.message, 'error');
		else if (m.type === 'state') patchLocal(id, { state: m.state });
		else if (m.type === 'metrics') {
			patchLocal(id, { cpu: m.cpu, ram_mb: m.ram_mb, ram_max_mb: m.ram_max_mb, players: m.players, players_max: m.players_max });
			samples = pushCapped(samples, { t: Date.now(), cpu: m.cpu, ram: m.ram_mb }, 90);
		}
	}

	function onClosed(reason: CloseReason) {
		if (reason === 'deleted') {
			toast(t('console.deleted'), 'error');
			goto('/');
		}
	}

	function flush() {
		if (!queue.length) return;
		let next = lines;
		for (const l of queue) next = pushCapped(next, l, MAX_BUFFER);
		if (!stick || !live) unseen += queue.length;
		queue = [];
		lines = next;
	}

	function armExpiry() {
		clearTimeout(expireTimer);
		expireTimer = setTimeout(() => {
			snapshot = lines;
			expired = true;
		}, LIVE_TTL_MS);
	}

	function toggleLive() {
		if (live) {
			snapshot = lines;
			expired = false;
			clearTimeout(expireTimer);
		} else {
			snapshot = null;
			expired = false;
			unseen = 0;
			stick = true;
			armExpiry();
			scrollToEnd();
		}
	}

	async function scrollToEnd() {
		await tick();
		if (scroller) scroller.scrollTop = scroller.scrollHeight;
	}

	function onScroll() {
		const near = isNearBottom(scroller.scrollHeight, scroller.scrollTop, scroller.clientHeight);
		stick = near;
		if (near) unseen = 0;
	}

	// Autoscroll inteligente: solo se pega al final si la persona no se alejó leyendo.
	$effect(() => {
		shown;
		if (stick && live) scrollToEnd();
	});
	$effect(() => {
		const watch = new ResizeObserver(() => stick && live && scrollToEnd());
		watch.observe(scroller);
		return () => watch.disconnect();
	});

	function send() {
		const text = command.trim();
		if (!text || !canSend) return;
		conn?.send(text);
		history = [text, ...history.filter((h) => h !== text)].slice(0, 50);
		historyPos = -1;
		command = '';
		stick = true;
		if (live) armExpiry();
	}
	function cmdKey(e: KeyboardEvent) {
		if (e.key === 'ArrowUp' && history.length) {
			historyPos = Math.min(historyPos + 1, history.length - 1);
			command = history[historyPos];
			e.preventDefault();
		} else if (e.key === 'ArrowDown') {
			historyPos = Math.max(historyPos - 1, -1);
			command = historyPos < 0 ? '' : history[historyPos];
			e.preventDefault();
		}
	}

	async function copy() {
		try {
			await navigator.clipboard.writeText(filtered.map((l) => `${formatClock(l.ts)} ${l.level.toUpperCase()} ${l.text}`).join('\n'));
			toast(t('console.copied', { n: filtered.length }));
		} catch {
			toast(t('console.copyFail'), 'error');
		}
	}
	function clear() {
		lines = [];
		if (snapshot) snapshot = [];
		unseen = 0;
	}

	onMount(() => {
		conn = api.openConsole(id, { onMessage: handle, onStatus: (s) => (status = s), onClosed });
		flushTimer = setInterval(flush, 120);
		announceTimer = setInterval(() => {
			if (!live) return;
			const s = summarizeNew(lines.slice(announced));
			announced = lines.length;
			announce = s.total ? t('console.announce', { n: s.total, w: s.warn, e: s.error }) : '';
		}, 8000);
		armExpiry();
	});
	onDestroy(() => {
		conn?.close();
		clearInterval(flushTimer);
		clearInterval(announceTimer);
		clearTimeout(expireTimer);
	});

	const levelLabel = { debug: 'DEBUG', info: 'INFO', warn: 'WARN', error: 'ERROR', chat: 'CHAT', command: 'CMD', system: 'COLMENA' } as const;
	const chartCpu = $derived(samples.map((s) => ({ t: s.t, v: s.cpu })));
	const chartRam = $derived(samples.map((s) => ({ t: s.t, v: s.ram })));
</script>

<div class="console" class:split>
	<div class="main card">
		<div class="bar" role="toolbar" aria-label={t('console.tools')}>
			<div class="search">
				<input
					class="input mono"
					type="search"
					bind:value={query}
					placeholder={t('console.search')}
					aria-label={t('console.search')}
					aria-invalid={matcher.error ? 'true' : undefined}
					aria-describedby={matcher.error ? 'search-err' : undefined}
					autocomplete="off"
					spellcheck="false"
				/>
				<button class="btn sm icon tog" aria-pressed={caseSensitive} title={t('console.case')} aria-label={t('console.case')} onclick={() => (caseSensitive = !caseSensitive)}>Aa</button>
				<button class="btn sm icon tog mono" aria-pressed={useRegex} title={t('console.regex')} aria-label={t('console.regex')} onclick={() => (useRegex = !useRegex)}>.*</button>
			</div>
			<div class="seg" role="group" aria-label={t('console.level')}>
				{#each ['all', 'info', 'warn', 'error'] as const as lv}
					<button class="btn sm" class:on={minLevel === lv} aria-pressed={minLevel === lv} onclick={() => (minLevel = lv)}>
						{t(`level.${lv}`)}{#if lv === 'error' && levels.error}<span class="mono n bad">{levels.error}</span>{/if}
					</button>
				{/each}
			</div>
			<div class="tools">
				<button class="btn sm icon ghost" onclick={copy} aria-label={t('console.copy')} title={t('console.copy')}><Copy size={16} /></button>
				<button class="btn sm icon ghost" onclick={clear} aria-label={t('console.clear')} title={t('console.clear')}><Broom size={16} /></button>
				<button class="btn sm ghost" aria-pressed={split} onclick={() => (split = !split)}><ChartLine size={16} />{t('console.split')}</button>
				<button class="btn sm live" class:primary={live} aria-pressed={live} onclick={toggleLive}>{live ? t('console.live') : t('console.paused')}</button>
			</div>
		</div>

		{#if matcher.error}
			<p class="err note" id="search-err" role="alert">{t(`search.err.${matcher.error}`)}</p>
		{/if}
		{#if expired}
			<p class="note warn" role="status">
				{t('console.expired')}
				<button class="btn sm" onclick={toggleLive}>{t('console.resume')}</button>
			</p>
		{:else if !live}
			<p class="note" role="status">{t('console.pausedNote')}</p>
		{/if}

		<div class="logwrap">
		<!-- svelte-ignore a11y_no_noninteractive_tabindex -->
		<div
			class="log mono"
			bind:this={scroller}
			onscroll={onScroll}
			role="log"
			aria-live="off"
			aria-label={t('console.log')}
			tabindex="0"
		>
			{#if status === 'connecting' && !shown.length}
				<div class="ph" aria-busy="true">
					{#each [60, 82, 45, 70, 58] as w}<div class="skeleton" style="width:{w}%;height:14px"></div>{/each}
				</div>
			{:else if !shown.length}
				<p class="ph-text dim">{filtered.length === 0 && (query || minLevel !== 'all') ? t('console.noMatch') : t('console.empty')}</p>
			{/if}
			{#if filtered.length > shown.length}
				<p class="more dim">{t('console.truncated', { n: shown.length })}</p>
			{/if}
			{#each shown as l (l.id)}
				<div class="ln" data-level={l.level}>
					<span class="ts">{formatClock(l.ts)}</span>
					<span class="lv">{levelLabel[l.level]}</span>
					<span class="tx">{#each splitByRanges(l.text, matcher.ranges(l.text)) as p}{#if p.hit}<mark>{p.text}</mark>{:else}{p.text}{/if}{/each}</span>
				</div>
			{/each}
		</div>
		{#if !stick && live}
			<button class="btn sm jump" onclick={() => { stick = true; unseen = 0; scrollToEnd(); }}>
				<ArrowLineDown size={16} />{unseen > 0 ? t('console.jump', { n: unseen }) : t('console.toEnd')}
			</button>
		{/if}
		</div>

		<form
			class="cmd"
			onsubmit={(e) => {
				e.preventDefault();
				send();
			}}
		>
			<label for="cmd-{id}" class="sr-only">{t('console.command')}</label>
			<span class="prompt mono" aria-hidden="true">&gt;</span>
			<input
				id="cmd-{id}"
				class="input mono"
				bind:value={command}
				onkeydown={cmdKey}
				disabled={!canSend}
				placeholder={!can.act(instances.list.find((i) => i.id === id), 'console') ? t('console.viewerOnly') : canSend ? t('console.commandHint') : instState === 'running' ? t('console.connecting') : t('console.notRunning')}
				autocomplete="off"
				autocapitalize="off"
				spellcheck="false"
			/>
			<button class="btn primary" type="submit" disabled={!canSend || !command.trim()}>{t('console.send')}</button>
		</form>
		<div class="foot dim">
			<span>{status === 'open' ? t('console.connected') : status === 'closed' ? t('console.closed') : t('console.reconnecting')}</span>
			<span class="mono">{t('console.count', { shown: shown.length, total: source.length })}</span>
		</div>
		<div class="sr-only" aria-live="polite" aria-atomic="true">{announce}</div>
	</div>

	{#if split}
		<aside class="side card" aria-label={t('console.metrics')}>
			<LineChart points={chartCpu} max={100} label={t('field.cpu')} format={(v) => `${Math.round(v)}%`} formatTime={formatClock} />
			<LineChart points={chartRam} max={ramMax || 4096} label={t('field.ram')} format={formatMb} formatTime={formatClock} color="var(--ok)" />
			{#if samples.length < 2}<p class="hint">{t('console.noSamples')}</p>{/if}
		</aside>
	{/if}
</div>

<style>
	.console {
		display: grid;
		grid-template-columns: minmax(0, 1fr);
		gap: 12px;
	}
	.console.split {
		grid-template-columns: minmax(0, 1fr) 320px;
		align-items: start;
	}
	@media (max-width: 960px) {
		.console.split {
			grid-template-columns: minmax(0, 1fr);
		}
		.side {
			order: -1;
		}
	}
	.main {
		display: flex;
		flex-direction: column;
		overflow: hidden;
		background: var(--well);
	}
	.bar {
		display: flex;
		flex-wrap: wrap;
		gap: 8px;
		padding: 8px;
		border-bottom: 1px solid var(--rule);
		background: var(--card);
	}
	.search {
		display: flex;
		gap: 4px;
		flex: 1 1 240px;
		min-width: 0;
	}
	.search .input {
		min-height: 32px;
		font-size: 13px;
	}
	@media (pointer: coarse) {
		.search .input {
			min-height: 44px;
		}
	}
	.tog {
		flex: none;
	}
	.tog[aria-pressed='true'] {
		border-color: var(--accent);
		color: var(--accent-text);
		background: color-mix(in srgb, var(--accent) 14%, transparent);
	}
	.seg {
		display: flex;
		gap: 2px;
	}
	.seg .btn {
		background: transparent;
		border-color: var(--rule);
		color: var(--muted);
		border-radius: 0;
		gap: 6px;
	}
	.seg .btn:first-child {
		border-radius: var(--r-ctl) 0 0 var(--r-ctl);
	}
	.seg .btn:last-child {
		border-radius: 0 var(--r-ctl) var(--r-ctl) 0;
	}
	/* Seleccionado como el chip de OpenSea 61804dea-d56d-48b8-9e18-e4d14da6bb36: relleno blanco al 8 %, borde al 12 %. */
	.seg .btn.on {
		background: color-mix(in srgb, var(--text) 8%, transparent);
		color: var(--text);
		border-color: color-mix(in srgb, var(--text) 12%, transparent);
	}
	.n.bad {
		color: var(--bad-text);
		font-size: 12px;
	}
	.tools {
		display: flex;
		gap: 4px;
		margin-left: auto;
		flex-wrap: wrap;
	}
	.tools [aria-pressed='true']:not(.live) {
		color: var(--text);
		background: var(--control);
	}
	.note {
		margin: 0;
		padding: 8px 12px;
		font-size: 13px;
		display: flex;
		align-items: center;
		gap: 10px;
		flex-wrap: wrap;
		border-bottom: 1px solid var(--rule);
		color: var(--muted);
	}
	.note.warn {
		color: var(--warn-text);
		background: color-mix(in srgb, var(--warn-text) 6%, transparent);
	}
	.log {
		position: relative;
		height: min(58dvh, 560px);
		min-height: 260px;
		overflow: auto;
		padding: 6px 0;
		font-size: 12.5px;
		line-height: 1.55;
		overscroll-behavior: none;
	}
	.log:focus-visible {
		outline-offset: -2px;
	}
	/* Refero ed5f286a-f231-4742-883f-44d032645db9 – Laravel Cloud, visor de logs: marca de hora mono atenuada, nivel entre
	   corchetes de color, mensaje, y una línea de estado centrada en mayúsculas mono («LATEST AS OF ...») al pie. */
	.ln {
		display: grid;
		grid-template-columns: 64px 62px minmax(0, 1fr);
		gap: 10px;
		padding: 1px 12px 1px 9px;
		border-left: 3px solid transparent;
		white-space: pre-wrap;
		overflow-wrap: anywhere;
	}
	.ln {
		border-radius: 0 4px 4px 0;
		transition: background var(--t);
	}
	.ln:hover {
		background: color-mix(in srgb, var(--text) 4%, transparent);
	}
	@media (max-width: 640px) {
		.ln {
			grid-template-columns: auto minmax(0, 1fr);
			grid-template-areas: 'ts lv' 'tx tx';
			gap: 0 10px;
			padding-block: 3px;
		}
		.ts {
			grid-area: ts;
		}
		.lv {
			grid-area: lv;
		}
		.tx {
			grid-area: tx;
		}
	}
	.ts {
		color: var(--dim);
	}
	.lv {
		font-size: 11px;
		line-height: 1.75;
		color: var(--dim);
	}
	.lv::before {
		content: '[';
	}
	.lv::after {
		content: ']';
	}
	.tx {
		color: var(--text);
	}
	.ln[data-level='debug'] .tx {
		color: var(--dim);
	}
	.ln[data-level='info'] .lv,
	.ln[data-level='command'] .lv {
		color: var(--accent-text);
	}
	.ln[data-level='chat'] .lv {
		color: var(--muted);
	}
	.ln[data-level='chat'] .tx {
		color: var(--text);
	}
	.ln[data-level='command'] .tx::before {
		content: '> ';
		color: var(--accent-text);
	}
	.ln[data-level='system'] .lv,
	.ln[data-level='system'] .tx {
		color: var(--muted);
		font-style: italic;
	}
	.ln[data-level='warn'] {
		border-left-color: var(--warn-text);
		background: color-mix(in srgb, var(--warn-text) 5%, transparent);
	}
	.ln[data-level='warn'] .lv {
		color: var(--warn-text);
	}
	.ln[data-level='error'] {
		border-left-color: var(--bad);
		background: color-mix(in srgb, var(--bad) 8%, transparent);
	}
	.ln[data-level='error'] .lv,
	.ln[data-level='error'] .tx {
		color: var(--bad-text);
	}
	mark {
		background: color-mix(in srgb, var(--accent) 40%, transparent);
		color: var(--text);
		border-radius: 2px;
		padding: 0 1px;
	}
	.ph {
		display: grid;
		gap: 10px;
		padding: 12px;
	}
	.ph-text {
		padding: 12px;
		margin: 0;
		font-family: var(--font);
		font-size: 13px;
	}
	/* «Load older» de Laravel Cloud: aviso centrado al inicio de la lista. */
	.more {
		margin: 0 12px 6px;
		padding: 8px 12px;
		border: 1px solid var(--rule);
		border-radius: var(--r-ctl);
		text-align: center;
		font-family: var(--font);
		font-size: 13px;
	}
	.logwrap {
		position: relative;
	}
	.jump {
		position: absolute;
		right: 14px;
		bottom: 12px;
		backdrop-filter: blur(16px);
		background: color-mix(in srgb, var(--canvas) 85%, transparent);
		border-color: var(--edge);
	}
	.cmd {
		display: flex;
		align-items: center;
		gap: 8px;
		padding: 8px;
		border-top: 1px solid var(--rule);
		background: var(--card);
	}
	.prompt {
		color: var(--accent-text);
		padding-left: 4px;
	}
	.cmd .input {
		flex: 1;
	}
	.foot {
		display: flex;
		justify-content: space-between;
		padding: 8px 12px;
		font-family: var(--mono);
		font-size: 11px;
		font-weight: 500;
		letter-spacing: 0.1em;
		text-transform: uppercase;
		border-top: 1px solid var(--rule);
	}
	.side {
		display: grid;
		gap: 18px;
		padding: 14px;
	}
</style>
