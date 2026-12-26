<script lang="ts">
	import ArrowSquareOut from 'phosphor-svelte/lib/ArrowSquareOut';
	import DeviceMobile from 'phosphor-svelte/lib/DeviceMobile';
	import { api } from '#lib/api.ts';
	import { t } from '#lib/i18n/index.ts';
	import Dialog from './Dialog.svelte';

	/** Guía «Úsalo en el celular». `server` es una instancia de Minecraft desde la que mirar si hay Tailscale. */
	let { server = '' }: { server?: string } = $props();

	let open = $state(false);
	let ip = $state('');
	const port = $derived(typeof location === 'undefined' || !location.port ? '8420' : location.port);
	const already = $derived(typeof location !== 'undefined' && location.protocol === 'https:' && location.hostname.endsWith('.ts.net'));

	function show() {
		open = true;
		if (server) api.mcAccess(server).then((a) => (ip = a.tailscale ?? ''), () => {});
	}
</script>

<button type="button" class="btn" onclick={show}><DeviceMobile size={18} />{t('phone.open')}</button>

<Dialog bind:open label={t('phone.open')}>
	<div class="box">
		<h2>{t('phone.open')}</h2>
		<p>{already ? t('phone.ready') : t('phone.lead')}</p>
		{#if !already}
			<p class="note" class:warn={!ip}>{ip ? t('phone.found', { ip }) : t('phone.missing')}</p>
			<ol>
				{#if !ip}<li>{t('phone.s1')}</li>{/if}
				<li>{t('phone.s2')}</li>
				<li>{t('phone.s3', { port })}</li>
				<li>{t('phone.s4')}</li>
			</ol>
		{/if}
		<ul>
			<li>{t('phone.ios')}</li>
			<li>{t('phone.android')}</li>
		</ul>
		<div class="row">
			<a class="btn sm" href="https://tailscale.com/download" target="_blank" rel="noopener noreferrer">{t('phone.get')}<ArrowSquareOut size={14} /></a>
			<button class="btn sm ghost" type="button" onclick={() => (open = false)}>{t('common.close')}</button>
		</div>
	</div>
</Dialog>

<style>
	.box {
		display: grid;
		gap: 12px;
		padding: 22px;
		font-size: 14px;
	}
	ol,
	ul {
		display: grid;
		gap: 8px;
		padding-left: 22px;
		list-style: revert;
		overflow-wrap: anywhere;
	}
	.row {
		display: flex;
		justify-content: space-between;
		flex-wrap: wrap;
		gap: 8px;
	}
</style>
