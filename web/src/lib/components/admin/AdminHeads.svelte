<script lang="ts">
	// Cabezas con la skin de cada jugador (solo la cuenta dueña): encendido de entrada, porque sus nombres van a Mojang.
	import UserFocus from 'phosphor-svelte/lib/UserFocus';
	import Panel from '#lib/components/Panel.svelte';
	import { api } from '#lib/api.ts';
	import { t } from '#lib/i18n/index.ts';
	import { errorMessage, toast } from '#lib/stores.svelte.ts';

	let enabled = $state<boolean | null>(null);
	let busy = $state(false);
	let error = $state('');

	async function load() {
		error = '';
		try {
			enabled = (await api.getHeads()).enabled;
		} catch (e) {
			error = errorMessage(e);
		}
	}
	$effect(() => {
		load();
	});

	async function toggle(e: Event & { currentTarget: HTMLInputElement }) {
		const box = e.currentTarget;
		busy = true;
		error = '';
		try {
			enabled = (await api.putHeads(box.checked)).enabled;
			toast(t('settings.saved'));
		} catch (er) {
			box.checked = !box.checked;
			error = errorMessage(er);
		} finally {
			busy = false;
		}
	}
</script>

<Panel id="h-heads" title={t('admin.heads.title')} icon={UserFocus} hue="sky">
	<p class="muted lead">{t('admin.heads.lead')}</p>
	{#if enabled !== null}
		<label class="check"><input type="checkbox" checked={enabled} disabled={busy} onchange={toggle} />{t('admin.heads.label')}</label>
	{/if}
	{#if error}<p class="err" role="alert">{error}</p>{/if}
</Panel>

<style>
	.lead {
		font-size: 14px;
		margin-bottom: 6px;
	}
</style>
