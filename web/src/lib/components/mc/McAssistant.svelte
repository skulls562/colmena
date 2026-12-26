<script lang="ts">
	import Check from 'phosphor-svelte/lib/Check';
	import PaperPlaneRight from 'phosphor-svelte/lib/PaperPlaneRight';
	import Sparkle from 'phosphor-svelte/lib/Sparkle';
	import StopCircle from 'phosphor-svelte/lib/StopCircle';
	import Trash from 'phosphor-svelte/lib/Trash';
	import { onDestroy, onMount, tick } from 'svelte';
	import { page } from '$app/state';
	import { api } from '#lib/api.ts';
	import { relativeTime } from '#lib/format.ts';
	import { t, tAssistantMessage, tAssistantMissing, tAssistantNotice } from '#lib/i18n/index.ts';
	import { tAction } from '#lib/minecraft/actionsText.en.ts';
	import { errorCode, formatTokens, openProposals, pendingQuestion, reachOf, retryAfter, totalTokens } from '#lib/minecraft/assistant.ts';
	import { isSoon } from '#lib/minecraft/soon.ts';
	import type { AssistantConversation, AssistantMessage, AssistantSettings } from '#lib/minecraft/types.ts';
	import { can, errorMessage, toast } from '#lib/stores.svelte.ts';
	import type { Instance } from '#lib/types.ts';
	import ComingSoon from '../ComingSoon.svelte';
	import ConfirmDialog from '../ConfirmDialog.svelte';
	import EmptyState from '../EmptyState.svelte';
	import AssistantText from './AssistantText.svelte';
	import ProposalCard from './ProposalCard.svelte';

	/**
	 * Chat del asistente de la instancia. La conversación vive en el servidor (hasta 60 mensajes); aquí se lee, se pregunta, se cancela y se
	 * borra. Todo lo que contesta el modelo es texto plano no confiable (`AssistantText`) y lo único que hace algo es «Aplicar» en una tarjeta
	 * de propuesta ya validada por el servidor.
	 */
	let { inst }: { inst: Instance } = $props();

	let conv = $state<AssistantConversation | null>(null);
	let settings = $state<AssistantSettings | null>(null);
	let soon = $state(false);
	let error = $state<string | null>(null);
	let text = $state('');
	/** El aviso del doctor sobre el que se pregunta (viene de «Preguntar sobre esto»). */
	let incident = $state(page.url.searchParams.get('incidente') ?? '');
	let waiting = $state<{ question: AssistantMessage; since: number } | null>(null);
	let elapsed = $state(0);
	let wait = $state(0);
	let notice = $state<{ tone: 'warn' | 'note'; text: string } | null>(null);
	let forgetOpen = $state(false);
	let scroller: HTMLDivElement | undefined = $state();
	let controller: AbortController | null = null;
	let clock: ReturnType<typeof setInterval> | undefined;
	let poll: ReturnType<typeof setInterval> | undefined;

	const SUGGEST = ['mc.as.s1', 'mc.as.s2', 'mc.as.s3', 'mc.as.s4'] as const;
	const messages = $derived(conv?.messages ?? []);
	const shown = $derived(waiting ? [...messages, waiting.question] : messages);
	const thinking = $derived(!!waiting);
	/** Hay una respuesta en curso que no empezó esta pantalla (se recargó la página): se espera a que termine. */
	const remoteBusy = $derived(!!conv?.busy && !waiting);
	const canAsk = $derived(can.operate && !!conv?.ready && !thinking && !remoteBusy && wait === 0);
	const open = $derived(openProposals(messages));
	const reach = $derived(settings ? reachOf(settings.provider, settings.url) : null);

	async function toEnd() {
		await tick();
		if (scroller) scroller.scrollTop = scroller.scrollHeight;
	}
	async function load() {
		try {
			conv = await api.mcAssistant(inst.id);
			error = null;
			toEnd();
		} catch (e) {
			if (isSoon(e)) soon = true;
			else if (!conv) error = errorMessage(e);
		}
	}
	async function loadSettings() {
		if (!can.admin) return;
		try {
			settings = await api.mcAssistantSettings();
		} catch {
			settings = null;
		}
	}
	onMount(() => {
		void load();
		void loadSettings();
		poll = setInterval(() => {
			if (remoteBusy && document.visibilityState === 'visible') void load();
		}, 3000);
		// Un aviso del doctor trae su pregunta propuesta: la persona la manda con su clic.
		if (incident && !text) text = t('mc.as.aboutIncident');
	});
	onDestroy(() => {
		controller?.abort();
		clearInterval(clock);
		clearInterval(poll);
	});

	function startClock() {
		elapsed = 0;
		clearInterval(clock);
		clock = setInterval(() => (elapsed = waiting ? Math.floor((Date.now() - waiting.since) / 1000) : 0), 1000);
	}
	function countdown(seconds: number) {
		wait = seconds;
		const id = setInterval(() => {
			wait = Math.max(0, wait - 1);
			if (wait === 0) clearInterval(id);
		}, 1000);
	}

	async function ask(q: string) {
		const body = q.trim();
		if (!body || !canAsk) return;
		notice = null;
		const about = incident;
		waiting = { question: pendingQuestion(body, about || undefined), since: Date.now() };
		startClock();
		controller = new AbortController();
		const mine = controller;
		toEnd();
		try {
			await api.mcAssistantAsk(inst.id, body, about || undefined, mine.signal);
			text = '';
			incident = '';
			await load();
		} catch (e) {
			if (mine.signal.aborted) notice = { tone: 'note', text: t('mc.as.canceled') };
			else if (errorCode(e) === 'canceled') notice = { tone: 'note', text: t('mc.as.canceled') };
			else if (errorCode(e) === 'assistant_off') {
				notice = { tone: 'warn', text: errorMessage(e) };
				await load();
			} else if (errorCode(e) === 'too_many_requests') {
				const s = retryAfter(e);
				notice = { tone: 'warn', text: s ? t('mc.as.tooMany', { s }) : errorMessage(e) };
				if (s) countdown(Math.min(s, 600));
			} else notice = { tone: 'warn', text: errorMessage(e) };
		} finally {
			waiting = null;
			controller = null;
			clearInterval(clock);
			toEnd();
		}
	}
	/** Cortar la espera: la petición se aborta (el servidor cancela y no guarda nada) y, por si se recargó la página, se avisa también a `…/cancel`. */
	async function cancel() {
		controller?.abort();
		try {
			await api.mcAssistantCancel(inst.id);
		} catch {
			/* ya se abortó la petición; nada más que hacer */
		}
		if (!waiting) await load();
	}
	async function forget() {
		try {
			await api.mcAssistantForget(inst.id);
			await load();
			toast(t('mc.as.forgotten'));
		} catch (e) {
			toast(errorMessage(e), 'error');
		}
	}
	async function applied() {
		await load();
	}
	const tokensLine = $derived(
		conv && totalTokens(conv.usage) > 0
			? t('mc.as.tokensChat', { n: formatTokens(totalTokens(conv.usage)) }) + (reach === 'local' ? ` · ${t('mc.as.costFree')}` : reach ? ` · ${t('mc.as.costPaid')}` : '')
			: ''
	);
	const barLine = $derived([tokensLine, open ? t('mc.as.openProposals', { n: open }) : ''].filter(Boolean).join(' · '));
</script>

{#if soon}
	<ComingSoon title={t('mc.as.soonTitle')} body={t('mc.as.soonBody')} />
{:else if error && !conv}
	<EmptyState tone="error" title={t('mc.as.errorTitle')} body={error}><button class="btn" onclick={load}>{t('common.retry')}</button></EmptyState>
{:else if !conv}
	<div class="skeleton" style="height:300px" aria-busy="true"></div>
{:else}
	<div class="as">
		{#if !conv.ready}
			<div class="off" role="status">
				<Sparkle size={20} />
				<div>
					<strong>{t('mc.as.offTitle')}</strong>
					<p class="muted">{tAssistantMissing(conv.missing_code, conv.missing) || t('mc.as.offBody')}</p>
					{#if can.admin}
						<a class="btn sm primary" href="/admin?seccion=asistente">{t('mc.as.offSettings')}</a>
					{:else}
						<p class="dim small">{t('mc.as.offAskAdmin')}</p>
					{/if}
				</div>
			</div>
		{/if}

		{#if barLine || can.operate && messages.length}
			<div class="bar">
				<span class="dim small">{barLine}</span>
				{#if can.operate && messages.length}<button class="btn sm ghost" onclick={() => (forgetOpen = true)} disabled={thinking}><Trash size={14} />{t('mc.as.forget')}</button>{/if}
			</div>
		{/if}

		<!-- svelte-ignore a11y_no_noninteractive_tabindex -->
		<div class="thread" bind:this={scroller} role="log" aria-live="polite" aria-label={t('mc.nav.asistente')} tabindex="0">
			{#if !shown.length}
				<p class="muted empty">{t('mc.as.empty')}</p>
			{/if}
			{#each shown as m (m.id)}
				<article class="msg" data-role={m.role} data-system={m.system || undefined}>
					{#if m.system}
						<p class="sys"><Check size={14} weight="bold" /><span>{tAssistantMessage(m)}</span></p>
					{:else}
						<header class="mh">
							<span>{m.role === 'user' ? (m.user ?? t('mc.as.you')) : t('mc.as.assistant')}</span>
							{#if m.at}<span class="dim">{relativeTime(m.at)}</span>{/if}
						</header>
						{#if m.role === 'user'}
							<p class="ubody">{m.text}</p>
						{:else}
							<AssistantText text={tAssistantMessage(m)} />
						{/if}
						{#if m.notices?.length}
							<div class="note warn notices" role="note" aria-label={t('mc.as.notices')}>
								<strong>{t('mc.as.notices')}</strong>
								<ul>{#each m.notices as n, i (i)}<li>{tAssistantNotice(n, m.notice_codes?.[i], (id, fb) => tAction(id, 'title', fb))}</li>{/each}</ul>
							</div>
						{/if}
						{#each m.proposals ?? [] as p (p.id)}
							<ProposalCard {inst} {p} onapplied={applied} onchanged={load} />
						{/each}
						{#if m.role === 'assistant' && (m.model || m.usage)}
							<p class="dim meta">{m.model ?? ''}{#if m.usage && totalTokens(m.usage)}{m.model ? ' · ' : ''}{t('mc.as.tokens', { n: formatTokens(totalTokens(m.usage)) })}{/if}</p>
						{/if}
					{/if}
				</article>
			{/each}
			{#if thinking}
				<div class="think" role="status">
					<span class="dots" aria-hidden="true"><i></i><i></i><i></i></span>
					<span>{t('mc.as.thinking')}</span>
					<span class="dim mono">{elapsed} s</span>
					<button class="btn sm" onclick={cancel}><StopCircle size={15} />{t('common.cancel')}</button>
				</div>
			{/if}
			{#if remoteBusy}
				<div class="think" role="status">
					<span class="dots" aria-hidden="true"><i></i><i></i><i></i></span>
					<span>{t('mc.as.busyElsewhere')}</span>
					{#if can.operate}<button class="btn sm" onclick={cancel}><StopCircle size={15} />{t('common.cancel')}</button>{/if}
				</div>
			{/if}
		</div>

		{#if notice}<p class={notice.tone === 'warn' ? 'note warn' : 'note'} role="status">{notice.text}</p>{/if}

		{#if !messages.length && !thinking && can.operate && conv.ready}
			<div class="chips" role="group" aria-label={t('mc.as.suggestions')}>
				{#each SUGGEST as k (k)}<button class="chip" onclick={() => ask(t(k))} disabled={!canAsk}>{t(k)}</button>{/each}
			</div>
		{/if}

		{#if can.operate}
			{#if incident}
				<p class="about dim small">{t('mc.as.aboutTag')} <button class="chip sm" onclick={() => (incident = '')} aria-label={t('mc.as.aboutDrop')}>×</button></p>
			{/if}
			<form class="send" onsubmit={(e) => { e.preventDefault(); void ask(text); }}>
				<label class="sr-only" for="as-in">{t('mc.as.ask')}</label>
				<input id="as-in" class="input" bind:value={text} placeholder={t('mc.as.placeholder')} maxlength="4000" autocomplete="off" disabled={!conv.ready || thinking || remoteBusy} />
				<button class="btn primary" type="submit" disabled={!canAsk || !text.trim()}><PaperPlaneRight size={16} />{wait ? `${wait} s` : t('mc.as.send')}</button>
			</form>
		{:else}
			<p class="hint">{t('mc.as.viewer')}</p>
		{/if}
		<p class="hint foot"><Sparkle size={13} /> {t('mc.as.rule')}</p>
		{#if reach}<p class="hint foot privacy">{reach === 'local' ? t('mc.as.privLocal') : reach === 'lan' ? t('mc.as.privLan') : t('mc.as.privNet')}</p>{/if}
	</div>
{/if}

<ConfirmDialog bind:open={forgetOpen} title={t('mc.as.forgetTitle')} body={t('mc.as.forgetBody')} confirmLabel={t('mc.as.forget')} onconfirm={forget} />

<style>
	.as {
		display: grid;
		gap: 12px;
		max-width: 780px;
	}
	.off {
		display: flex;
		gap: 14px;
		align-items: flex-start;
		padding: 16px 18px;
		border: 1px dashed var(--edge);
		border-radius: var(--r-card);
		background: var(--well);
		color: var(--muted);
	}
	.off strong {
		color: var(--text);
		font-weight: 500;
	}
	.off p {
		margin: 4px 0 10px;
		font-size: 14px;
	}
	.bar {
		display: flex;
		justify-content: space-between;
		align-items: center;
		gap: 8px;
		min-height: 32px;
	}
	.small {
		font-size: 13px;
	}
	.thread {
		display: grid;
		align-content: start;
		gap: 18px;
		max-height: min(60vh, 560px);
		min-height: 96px;
		overflow-y: auto;
		padding: 4px 2px 8px;
	}
	.empty {
		font-size: 14px;
	}
	.msg {
		display: grid;
		gap: 8px;
		max-width: 66ch;
		min-width: 0;
	}
	.msg[data-role='user'] {
		justify-self: end;
		text-align: right;
	}
	.msg[data-system] {
		max-width: none;
	}
	.mh {
		display: flex;
		gap: 10px;
		font-size: 12.5px;
		color: var(--muted);
	}
	.msg[data-role='user'] .mh {
		justify-content: flex-end;
	}
	.ubody {
		margin: 0;
		white-space: pre-wrap;
		overflow-wrap: anywhere;
		font-size: 14.5px;
		line-height: 1.6;
		background: var(--control);
		border: 1px solid var(--rule);
		border-radius: var(--r-card);
		padding: 8px 12px;
		text-align: left;
	}
	.sys {
		display: flex;
		gap: 8px;
		align-items: flex-start;
		margin: 0;
		font-size: 13.5px;
		color: var(--ok);
		overflow-wrap: anywhere;
	}
	.notices {
		text-align: left;
		font-size: 13px;
	}
	.notices ul {
		list-style: disc;
		margin: 4px 0 0;
		padding-left: 18px;
	}
	.meta {
		margin: 0;
		font-size: 12px;
	}
	.think {
		display: flex;
		align-items: center;
		gap: 10px;
		flex-wrap: wrap;
		font-size: 14px;
		color: var(--muted);
	}
	.dots {
		display: inline-flex;
		gap: 4px;
	}
	.dots i {
		width: 6px;
		height: 6px;
		border-radius: 50%;
		background: var(--accent-text);
		animation: pulse 1.2s var(--ease) infinite;
	}
	.dots i:nth-child(2) {
		animation-delay: 0.15s;
	}
	.dots i:nth-child(3) {
		animation-delay: 0.3s;
	}
	@keyframes pulse {
		0%,
		80%,
		100% {
			opacity: 0.25;
		}
		40% {
			opacity: 1;
		}
	}
	@media (prefers-reduced-motion: reduce) {
		.dots i {
			animation: none;
			opacity: 0.7;
		}
	}
	.chips {
		display: flex;
		flex-wrap: wrap;
		gap: 8px;
	}
	.about {
		display: flex;
		align-items: center;
		gap: 8px;
		margin: 0;
	}
	.send {
		display: grid;
		grid-template-columns: 1fr auto;
		gap: 8px;
	}
	.foot {
		display: flex;
		align-items: center;
		gap: 6px;
		font-size: 12.5px;
		margin: 0;
	}
	.privacy {
		margin-top: -6px;
	}
</style>
