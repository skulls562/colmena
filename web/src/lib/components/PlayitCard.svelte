<script lang="ts">
	import ArrowSquareOut from 'phosphor-svelte/lib/ArrowSquareOut';
	import { api } from '#lib/api.ts';
	import { t, type MessageKey } from '#lib/i18n/index.ts';
	import { errorMessage, toast } from '#lib/stores.svelte.ts';
	import type { PlayitState } from '#lib/types.ts';

	/** Solo para administradores. `port` es el puerto de este equipo al que debe apuntar el túnel. */
	let { id, port }: { id: string; port: number } = $props();

	let link = $state<PlayitState | null>(null);
	let busy = $state(false);

	let failed = $state<string | null>(null);
	let retry = $state(0);
	const take = (s: PlayitState) => {
		failed = null;
		link = s;
	};
	$effect(() => {
		const current = id;
		retry;
		const load = () =>
			api
				.playit(current)
				.then(take)
				.catch((e) => (failed = errorMessage(e)));
		load();
		const timer = setInterval(() => document.visibilityState === 'visible' && load(), 3_000);
		return () => clearInterval(timer);
	});

	async function run(action: (id: string) => Promise<PlayitState>) {
		busy = true;
		try {
			take(await action(id));
		} catch (e) {
			toast(errorMessage(e), 'error');
		} finally {
			busy = false;
		}
	}
	async function copy(text: string) {
		try {
			await navigator.clipboard.writeText(text);
			toast(t('mc.copied'));
		} catch {
			toast(t('console.copyFail'), 'error');
		}
	}
</script>

{#if failed && (!link || link.supported)}
	<p class="warn-text" role="alert">{t('mc.fail.playit')} {failed} <button class="btn sm" onclick={() => retry++}>{t('common.retry')}</button></p>
{/if}
{#if link?.supported}
	<div class="playit" aria-live="polite">
		{#if link.status === 'off'}
			<p>{t('playit.intro')}</p>
			<button class="btn primary" disabled={busy} onclick={() => run(api.playitConnect)}>{t('playit.connect')}</button>
		{:else}
			{#if link.status === 'waiting' && link.claim_url}
				<p>{t('playit.approve')}</p>
				<a class="btn primary" href={link.claim_url} target="_blank" rel="noopener noreferrer">{t('playit.open')}<ArrowSquareOut size={14} /></a>
				<span class="mono dim url">{link.claim_url}</span>
			{:else if link.status === 'online' && link.address}
				<p>{t('playit.online')}</p>
				<p><span class="mono">{link.address}</span> <button class="btn sm" onclick={() => copy(link!.address!)}>{t('mc.ov.copy')}</button></p>
				{#if link.local_port && link.local_port !== String(port)}<p class="warn-text">{t('playit.wrongPort', { got: link.local_port, port })}</p>{/if}
			{:else if link.status === 'no_tunnel'}
				<p>{t('playit.noTunnel', { port })}</p>
				<a class="btn sm" href="https://playit.gg/account/tunnels" target="_blank" rel="noopener noreferrer">{t('playit.tunnels')}<ArrowSquareOut size={14} /></a>
			{:else if link.status === 'downloading'}
				<p>{t('playit.downloading')}</p>
			{:else if link.status === 'error'}
				<p class="warn-text">{t(`playit.error.${link.error ?? 'api'}` as MessageKey)}</p>
				<button class="btn sm" disabled={busy} onclick={() => run(api.playitConnect)}>{t('common.retry')}</button>
			{/if}
			<button class="btn sm ghost" disabled={busy} onclick={() => run(api.playitDisconnect)}>{t('playit.disconnect')}</button>
		{/if}
	</div>
{/if}

<style>
	.playit {
		display: grid;
		justify-items: start;
		gap: 10px;
	}
	.url {
		font-size: 12px;
		overflow-wrap: anywhere;
	}
	.warn-text {
		color: var(--warn-text);
	}
</style>
