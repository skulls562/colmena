<script lang="ts">
	import Help from './Help.svelte';
	import { t } from '#lib/i18n/index.ts';
	import { coverStamp, sendImage } from '#lib/images.svelte.ts';
	import { can, errorMessage, toast } from '#lib/stores.svelte.ts';
	import type { Instance } from '#lib/types.ts';
	import Cover from './Cover.svelte';

	/** La portada de la instancia: la imagen que se quiera o, sin ella, la vista del mapa. */
	let { instance }: { instance: Instance } = $props();
	let busy = $state(false);

	async function send(file: File | null) {
		busy = true;
		try {
			await sendImage(`/api/instances/${encodeURIComponent(instance.id)}/cover`, file);
			coverStamp.n++;
			toast(t('cover.saved'));
		} catch (e) {
			toast(errorMessage(e), 'error');
		} finally {
			busy = false;
		}
	}
</script>

{#if can.owns(instance)}
	<section class="card cover-card" aria-labelledby="cv-h">
		<div class="shead"><h2 id="cv-h">{t('cover.title')}</h2><Help topic={t('cover.title')} text={t('cover.help')} /></div>
		<div class="shot"><Cover {instance} /></div>

		<div class="row">
			<label class="btn sm">
				{t('decor.upload')}
				<input class="sr-only" type="file" accept="image/png,image/jpeg,image/gif" disabled={busy} onchange={(e) => { const f = e.currentTarget.files?.[0]; e.currentTarget.value = ''; if (f) send(f); }} />
			</label>
			<button class="btn sm ghost" disabled={busy} onclick={() => send(null)}>{t('cover.back')}</button>
		</div>
	</section>
{/if}

<style>
	.cover-card {
		max-width: 720px;
		margin-top: 16px;
		padding: 16px;
		display: grid;
		gap: 10px;
	}
	.shot {
		width: min(320px, 100%);
		aspect-ratio: 16 / 9;
	}
	.row {
		display: flex;
		flex-wrap: wrap;
		gap: 8px;
	}
	label:focus-within {
		outline: 2px solid var(--accent);
		outline-offset: 2px;
	}
</style>
