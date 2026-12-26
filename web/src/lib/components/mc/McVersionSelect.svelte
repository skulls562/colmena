<!-- Refero: sin bloque copiado (select e .input de app.css). -->
<script lang="ts">
	import { api } from '#lib/api.ts';
	import { t } from '#lib/i18n/index.ts';
	import { versionFor, versionOptions } from '#lib/minecraft/reinstall.ts';
	import type { McVersion } from '#lib/minecraft/types.ts';

	let {
		id,
		software,
		value = $bindable(),
		disabled = false,
		describedby
	}: { id: string; software: string; value: unknown; disabled?: boolean; describedby?: string } = $props();

	let versions = $state<McVersion[]>([]);
	let failed = $state(false);
	let first = '';

	// Las versiones dependen del software; una respuesta que llega tarde se descarta.
	$effect(() => {
		const sw = software;
		let stale = false;
		first ||= sw;
		api
			.mcVersions(sw)
			.then((r) => {
				if (stale) return;
				versions = r.versions;
				failed = false;
				if (sw !== first) value = versionFor(r.versions, String(value ?? ''));
			})
			.catch(() => !stale && (failed = true));
		return () => (stale = true);
	});

	const current = $derived(String(value ?? ''));
	const options = $derived(versionOptions(versions, current));
</script>

{#if failed}
	<input {id} class="input mono" bind:value {disabled} autocomplete="off" aria-describedby={describedby} />
	<p class="hint">{t('mc.cr.versionsError')}</p>
{:else}
	<select {id} class="input mono" bind:value {disabled} aria-describedby={describedby}>
		{#if current === 'latest'}<option value="latest">{t('var.versionLatest')}</option>{/if}
		{#if !versions.length && current && current !== 'latest'}
			<option value={current}>{current}</option>
		{:else}
			{#each options as o (o.id)}
				<option value={o.id}>{o.id}{o.newest ? ` · ${t('mc.re.newest')}` : o.missing ? ` · ${t('mc.re.missing')}` : ''}</option>
			{/each}
		{/if}
	</select>
{/if}
