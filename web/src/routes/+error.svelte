<script lang="ts">
	import { page } from '$app/state';
	import { t } from '#lib/i18n/index.ts';
</script>

<section class="lost">
	<h1>{page.status}</h1>
	<p class="muted">{t('error.lost')}</p>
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
