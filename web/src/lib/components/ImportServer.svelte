<script lang="ts">
	import { onDestroy } from 'svelte';
	import { goto } from '$app/navigation';
	import { api } from '#lib/api.ts';
	import { t } from '#lib/i18n/index.ts';
	import { errorMessage, refreshInstances, toast } from '#lib/stores.svelte.ts';

	let file = $state<File | null>(null);
	let name = $state('');
	let accept = $state(false);
	let pct = $state<number | null>(null);
	let error = $state<string | null>(null);
	let upload: { abort(): void } | null = null;
	onDestroy(() => upload?.abort());

	async function send(e: SubmitEvent) {
		e.preventDefault();
		if (!file || !accept || pct !== null) return;
		error = null;
		pct = 0;
		try {
			const sending = api.importServer(file, { name: name.trim(), accept }, (p) => (pct = p.total ? Math.round((p.loaded / p.total) * 100) : 0));
			upload = sending;
			const out = await sending.promise;
			toast(t('transfer.started'));
			await refreshInstances();
			await goto(`/i/${out.instance}`);
		} catch (err) {
			error = errorMessage(err);
			pct = null;
		}
	}
</script>

<details class="card pad">
	<summary>{t('transfer.importTitle')}</summary>
	<form onsubmit={send}>
		<p class="muted">{t('transfer.importBody')}</p>
		<p class="hint">{t('transfer.importTrust')}</p>
		<div class="field">
			<label for="imp-file">{t('transfer.file')}</label>
			<input id="imp-file" type="file" accept=".zip,application/zip" onchange={(e) => (file = e.currentTarget.files?.[0] ?? null)} />
		</div>
		<div class="field">
			<label for="imp-name">{t('transfer.name')}</label>
			<input id="imp-name" class="input" bind:value={name} maxlength="60" autocomplete="off" />
		</div>
		<label class="inline"><input type="checkbox" bind:checked={accept} /> {t('transfer.accept')}</label>
		{#if pct !== null}<p role="status">{t('transfer.sending', { pct })}</p>{/if}
		{#if error}<p class="err" role="alert">{error}</p>{/if}
		<div><button class="btn" type="submit" disabled={!file || !accept || pct !== null}>{t('transfer.import')}</button></div>
	</form>
</details>

<style>
	.pad {
		padding: 0 18px;
		margin-top: 14px;
	}
	summary {
		min-height: 48px;
		display: flex;
		align-items: center;
		cursor: pointer;
	}
	form {
		display: grid;
		gap: 14px;
		padding-bottom: 18px;
	}
	form p {
		margin: 0;
	}
	.inline {
		display: flex;
		align-items: center;
		gap: 10px;
		min-height: var(--ctl-h);
		font-size: 14px;
	}
	.inline input {
		width: 18px;
		height: 18px;
		flex: none;
		accent-color: var(--accent);
	}
</style>
