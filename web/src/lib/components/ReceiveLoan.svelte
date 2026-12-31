<script lang="ts">
	/** Cargar el archivo que mandó un amigo: un servidor prestado o una devolución. `back`: se espera una devolución. */
	import { onDestroy } from 'svelte';
	import { goto } from '$app/navigation';
	import { api } from '#lib/api.ts';
	import { t } from '#lib/i18n/index.ts';
	import { errorMessage, refreshInstances, refreshLoans, toast } from '#lib/stores.svelte.ts';

	let { back = false }: { back?: boolean } = $props();
	const uid = $props.id();
	let file = $state<File | null>(null);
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
			const sending = api.receiveLoan(file, accept, (p) => (pct = p.total ? Math.round((p.loaded / p.total) * 100) : 0));
			upload = sending;
			const out = await sending.promise;
			toast(t(out.returned ? 'loan.receivedBack' : 'loan.received'));
			await Promise.all([refreshInstances(), refreshLoans()]);
			file = null;
			await goto(`/i/${out.instance}`);
		} catch (err) {
			error = errorMessage(err);
		} finally {
			pct = null;
		}
	}
</script>

<details class="card pad">
	<summary>{t(back ? 'loan.receiveBack' : 'loan.receiveTitle')}</summary>
	<form onsubmit={send}>
		<p class="muted">{t(back ? 'loan.receiveBackBody' : 'loan.receiveBody')}</p>
		<div class="field">
			<label for="{uid}-file">{t('loan.file')}</label>
			<input id="{uid}-file" type="file" accept=".colmena-prestamo" onchange={(e) => (file = e.currentTarget.files?.[0] ?? null)} />
		</div>
		<label class="inline"><input type="checkbox" bind:checked={accept} /> {t('transfer.accept')}</label>
		{#if pct !== null}<p role="status">{t('transfer.sending', { pct })}</p>{/if}
		{#if error}<p class="err" role="alert">{error}</p>{/if}
		<div><button class="btn" type="submit" disabled={!file || !accept || pct !== null}>{t('loan.receive')}</button></div>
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
		max-width: 68ch;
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
