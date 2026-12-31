<script lang="ts">
	// Campo de carpeta con su botón «Elegir…». No sale si ese equipo no deja elegir carpetas.
	import FolderOpen from 'phosphor-svelte/lib/FolderOpen';
	import { folders, loadFolders } from '#lib/folders.svelte.ts';
	import { t } from '#lib/i18n/index.ts';
	import FolderPicker from './FolderPicker.svelte';

	let {
		id,
		value = $bindable(''),
		label = t('folder.label'),
		help = t('folder.help'),
		error = ''
	}: { id: string; value: string; label?: string; help?: string; error?: string } = $props();

	let picking = $state(false);

	$effect(() => {
		if (!folders.now) loadFolders().catch(() => {}); // sin respuesta, el campo no sale
	});
</script>

{#if folders.now?.supported}
	<div class="field">
		<label for={id}>{label}</label>
		<div class="line">
			<input {id} class="input mono" bind:value autocomplete="off" autocapitalize="off" spellcheck="false" placeholder={t('folder.placeholder')} aria-invalid={error ? 'true' : undefined} aria-describedby="{id}-h" />
			<button type="button" class="btn" onclick={() => (picking = true)}><FolderOpen size={18} />{t('folder.choose')}</button>
		</div>
		<p id="{id}-h" class={error ? 'err' : 'hint'} aria-live="polite">{error || help}</p>
	</div>
	<FolderPicker bind:open={picking} onpick={(dir) => (value = dir)} />
{/if}

<style>
	.line {
		display: flex;
		gap: 8px;
	}
	.line .input {
		flex: 1;
		min-width: 0;
	}
</style>
