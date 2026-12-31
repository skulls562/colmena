<script lang="ts">
	import { page } from '$app/state';
	import { t } from '#lib/i18n/index.ts';
</script>

<section class="lost">
	<h1>{page.status}</h1>
	{#if page.status === 404}
		<p class="muted">{t('error.lost')}</p>
	{:else}
		<p class="muted" role="alert">{t('error.failed')}</p>
		<button type="button" class="btn primary" onclick={() => location.reload()}>{t('common.retry')}</button>
	{/if}
	<a class="btn" href="/">{t('error.home')}</a>
</section>

<style>
	.lost {
		display: grid;
		justify-items: center;
		gap: 12px;
		padding: 64px 20px;
		text-align: center;
	}
</style>
