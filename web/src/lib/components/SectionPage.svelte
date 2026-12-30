<script lang="ts">
	// Marco de Jugadores, Copias y Archivos: título con su cubo, y los estados de la lista de servidores.
	import type { Snippet } from 'svelte';
	import type { Icono } from '#lib/iconos.ts';
	import { t } from '#lib/i18n/index.ts';
	import { instances, refreshInstances } from '#lib/stores.svelte.ts';
	import Block from './Block.svelte';
	import EmptyState from './EmptyState.svelte';

	let { title, lead, icon, count, empty, children }: { title: string; lead?: string; icon: Icono; count: number; empty: string; children: Snippet } = $props();
</script>

<svelte:head><title>{title} · Colmena</title></svelte:head>

<div class="page section">
	<header>
		<Block name={icon} width={56} />
		<div>
			<h1>{title}</h1>
			{#if lead}<p class="muted">{lead}</p>{/if}
		</div>
	</header>
	{#if !instances.loaded && !instances.error}
		<div class="skeleton" style="height:180px" aria-busy="true"></div>
	{:else if instances.error && !instances.list.length}
		<EmptyState tone="error" title={t('lib.errorTitle')} body={instances.error}><button class="btn" onclick={refreshInstances}>{t('common.retry')}</button></EmptyState>
	{:else if !count}
		<EmptyState title={empty}><a class="btn" href="/">{t('sec.back')}</a></EmptyState>
	{:else}
		{@render children()}
	{/if}
</div>

<style>
	.section {
		display: grid;
		grid-template-columns: minmax(0, 1fr);
		align-content: start;
		gap: 16px;
		max-width: 968px;
	}
	header {
		display: flex;
		align-items: center;
		gap: 14px;
	}
	header div {
		min-width: 0;
	}
	p {
		margin: 0;
	}
</style>
