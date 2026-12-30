<script lang="ts">
	import ArrowsClockwise from 'phosphor-svelte/lib/ArrowsClockwise';
	import Panel from '#lib/components/Panel.svelte';
	import { api } from '#lib/api.ts';
	import { t } from '#lib/i18n/index.ts';
	import { errorMessage, toast } from '#lib/stores.svelte.ts';
	import type { Updates } from '#lib/types.ts';

	/** Con `settings`, el interruptor; sin él, el aviso, que solo se ve cuando hay una versión nueva. Comparten `info`. */
	let { settings = false, info = $bindable(null) }: { settings?: boolean; info?: Updates | null } = $props();
	let busy = $state(false);
	let error = $state('');

	async function load() {
		try {
			info = await api.getUpdates();
		} catch (e) {
			error = errorMessage(e);
		}
	}
	$effect(() => {
		if (!info) load();
	});

	async function toggle(e: Event & { currentTarget: HTMLInputElement }) {
		const box = e.currentTarget;
		busy = true;
		error = '';
		try {
			info = await api.putUpdates(box.checked);
			toast(t('settings.saved'));
		} catch (er) {
			box.checked = !box.checked;
			error = errorMessage(er);
		} finally {
			busy = false;
		}
	}
</script>

{#if !settings && info?.installed}
	<div class="note new" role="status">
		<p>{t('about.restart', { v: info.installed })}{#if info.others_running}&nbsp;{t('admin.upOthers', { n: info.others_running })}{/if}</p>
	</div>
{:else if !settings && info?.latest}
	<div class="note new" role="status">
		<p>{t('admin.upNew', { latest: info.latest, current: info.current })} {#if info.url}<a href={info.url} target="_blank" rel="noopener noreferrer">{t('admin.upNotes')}<span class="sr-only"> {t('admin.cf.newTab')}</span></a>{/if}</p>
		{#if info.command}
			<p>{t(info.apply ? 'admin.upPanel' : 'admin.upCommand')}</p>
			<code class="mono">{info.command}</code>
		{:else}
			<p>{t('admin.upManual')}</p>
		{/if}
		{#if info.others_running}<p>{t('admin.upOthers', { n: info.others_running })}</p>{/if}
	</div>
{/if}
{#if settings && (info || error)}
	<Panel id="h-up" title={t('admin.upTitle')} icon={ArrowsClockwise} hue="wax">
		<p class="muted lead">{t('admin.upLead')}</p>
		{#if info}
			{#if info.check && !info.latest && !info.installed}<p class="hint">{t(info.failed ? 'admin.upFailed' : 'admin.upNone', { current: info.current })}</p>{/if}
			<label class="check"><input type="checkbox" checked={info.check} disabled={busy} onchange={toggle} />{t('admin.upCheck')}</label>
		{/if}
		{#if error}<p class="err" role="alert">{error}</p>{/if}
	</Panel>
{/if}

<style>
	.new {
		display: grid;
		gap: 6px;
		margin-bottom: 16px;
	}
	code {
		overflow-wrap: anywhere;
		user-select: all;
	}
	.lead {
		font-size: 14px;
		margin-bottom: 6px;
	}
</style>
