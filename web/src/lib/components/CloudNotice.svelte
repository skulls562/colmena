<script lang="ts">
	import { onMount } from 'svelte';
	import { api, ApiError } from '#lib/api.ts';
	import { t } from '#lib/i18n/index.ts';
	import { session } from '#lib/stores.svelte.ts';

	/** «Conecta tu nube», en el inicio. Se puede descartar; lo recuerda este navegador para esta cuenta. */
	let state_ = $state<'hidden' | 'connect' | 'nogoogle' | 'key' | 'taken'>('hidden');
	const storage = () => `colmena.cloudNotice.${session.user?.id}`;

	onMount(async () => {
		if (localStorage.getItem(storage())) return;
		try {
			const s = await api.cloudStatus();
			if (s.drive !== 'ok') state_ = s.google ? 'connect' : 'nogoogle';
			else if (s.key !== 'ready') state_ = 'key';
		} catch (e) {
			// 409: la nube del equipo es de otra cuenta. Cualquier otro fallo no merece un aviso en el inicio.
			if (e instanceof ApiError && e.status === 409) state_ = 'taken';
		}
	});

	function dismiss() {
		localStorage.setItem(storage(), '1');
		state_ = 'hidden';
	}
</script>

{#if state_ !== 'hidden'}
	<section class="cloud" aria-labelledby="h-cloud-notice">
		<div>
			<h2 id="h-cloud-notice">{t(state_ === 'taken' ? 'signin.cloudTakenTitle' : state_ === 'key' ? 'signin.cloudKeyTitle' : 'signin.cloudTitle')}</h2>
			<p>{t(state_ === 'taken' ? 'signin.cloudTaken' : state_ === 'key' ? 'signin.cloudKey' : state_ === 'nogoogle' ? 'signin.cloudNoGoogle' : 'signin.cloudBody')}</p>
		</div>
		<div class="acts">
			{#if state_ === 'connect'}<a class="btn primary" href="/cuenta?conectar=drive">{t('cloud.connect')}</a>{/if}
			{#if state_ === 'key'}<a class="btn primary" href="/cuenta?conectar=clave">{t('cloud.keyCreate')}</a>{/if}
			<button type="button" class="btn ghost" onclick={dismiss}>{t('signin.dismiss')}</button>
		</div>
	</section>
{/if}

<style>
	.cloud {
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		justify-content: space-between;
		gap: 12px 20px;
		margin-bottom: 12px;
		padding: 14px 16px;
		border: 2px solid var(--accent-fill);
		border-radius: var(--r-card);
		background: var(--card);
	}
	.cloud > div:first-child {
		flex: 1 1 320px;
	}
	h2 {
		margin: 0 0 2px;
	}
	p {
		margin: 0;
		font-size: 14px;
		color: var(--muted);
	}
	.acts {
		display: flex;
		flex-wrap: wrap;
		gap: 8px;
	}
</style>
