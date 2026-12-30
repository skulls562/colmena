<script lang="ts">
	// Pie del menú: enlaces del autor y, para administradores, la versión con «Buscar actualizaciones».
	import { api } from '#lib/api.ts';
	import { t } from '#lib/i18n/index.ts';
	import { authorLinks, pixelPath } from '#lib/links.ts';
	import { classifyFailure } from '#lib/reauth.ts';
	import { can, errorMessage } from '#lib/stores.svelte.ts';
	import type { AdminProof, Updates } from '#lib/types.ts';
	import ProofAsk from './ProofAsk.svelte';

	let info = $state<Updates | null>(null);
	let busy = $state<'' | 'check' | 'apply'>('');
	let checked = $state(false);
	let error = $state('');
	let proof = $state<ReturnType<typeof ProofAsk>>();

	// Al pintar el menú solo se pide la versión: a GitHub se pregunta cuando alguien pulsa.
	$effect(() => {
		if (can.machine && !info)
			api.getUpdates('no').then(
				(u) => (info = u),
				() => {}
			);
	});

	async function check() {
		busy = 'check';
		error = '';
		try {
			info = await api.getUpdates('now');
			checked = true;
		} catch (e) {
			error = errorMessage(e);
		} finally {
			busy = '';
		}
	}

	async function apply(admin: AdminProof) {
		busy = 'apply';
		error = '';
		try {
			info = await api.applyUpdate(admin);
			checked = false;
		} catch (e) {
			if (!classifyFailure(e)) error = errorMessage(e);
			throw e;
		} finally {
			busy = '';
		}
	}
	const askApply = () => proof?.ask({ title: t('about.apply'), lead: t('about.applyLead') + (info?.others_running ? ` ${t('admin.upOthers', { n: info.others_running })}` : ''), label: t('about.apply'), run: apply });
</script>

<section class="about" aria-label={t('about.label')}>
	<div class="row">
		{#each authorLinks as l (l.name)}
			<a class="ico" href={l.url} target="_blank" rel="noopener noreferrer" aria-label="{l.name} {t('admin.cf.newTab')}" title={l.name}>
				<svg viewBox="0 0 12 12" width="24" height="24" shape-rendering="crispEdges" fill="currentColor" aria-hidden="true"><path d={pixelPath(l.pixels)} /></svg>
			</a>
		{/each}
		{#if info}<span class="ver mono">Colmena {info.current}</span>{/if}
	</div>
	{#if can.machine}
		<div class="news" aria-live="polite">
			{#if info?.installed}
				<p>{t('about.restart', { v: info.installed })}</p>
			{:else}
				{#if info?.latest}
					<p>{t('about.new', { latest: info.latest })}</p>
					{#if info.apply}
						<button type="button" class="btn sm primary" disabled={!!busy} onclick={askApply}>{t(busy === 'apply' ? 'about.applying' : 'about.apply')}</button>
					{:else if info.command}
						<p>{t('about.command')}</p>
						<code class="mono">{info.command}</code>
					{/if}
					{#if info.url}<a href={info.url} target="_blank" rel="noopener noreferrer">{t('about.download')}<span class="sr-only"> {t('admin.cf.newTab')}</span></a>{/if}
				{:else}
					{#if checked}<p>{t(info?.failed ? 'about.failed' : 'about.upToDate')}</p>{/if}
					<button type="button" class="btn sm ghost" disabled={!!busy} onclick={check}>{t(busy === 'check' ? 'about.checking' : 'about.check')}</button>
				{/if}
			{/if}
			{#if error}<p class="err" role="alert">{error}</p>{/if}
		</div>
	{/if}
</section>

<!-- Fuera del bloque para que el diálogo no herede su letra pequeña. -->
{#if can.machine}<ProofAsk bind:this={proof} />{/if}

<style>
	.about {
		flex: none;
		display: grid;
		gap: 4px;
		padding: 6px 12px 8px;
		border-bottom: 2px solid var(--line-dark);
		font-size: 12px;
		color: var(--muted);
	}
	.row {
		display: flex;
		align-items: center;
		gap: 4px;
	}
	.ico {
		display: grid;
		place-items: center;
		width: 36px;
		height: 36px;
		color: var(--muted);
	}
	.ico:hover {
		color: var(--text);
		background: var(--control);
	}
	.ver {
		margin-left: auto;
		min-width: 0;
		overflow-wrap: anywhere;
		text-align: right;
	}
	.news {
		display: grid;
		justify-items: start;
		gap: 4px;
		/* Con la orden de Linux a la vista no debe comerse la lista de instancias. */
		max-height: 30dvh;
		overflow-y: auto;
	}
	code {
		overflow-wrap: anywhere;
		user-select: all;
	}
</style>
