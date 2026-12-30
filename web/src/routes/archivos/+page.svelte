<script lang="ts">
	import SectionPage from '#lib/components/SectionPage.svelte';
	import WorldThumb from '#lib/components/WorldThumb.svelte';
	import { sortInstances } from '#lib/filters.ts';
	import { t } from '#lib/i18n/index.ts';
	import { serversFor } from '#lib/sections.ts';
	import { instances } from '#lib/stores.svelte.ts';

	const list = $derived(sortInstances(serversFor(instances.list, 'files')));
</script>

<SectionPage title={t('tab.files')} lead={t('sec.files.lead')} icon="libro" count={list.length} empty={t('sec.files.empty')}>
	<ul>
		{#each list as i (i.id)}
			<li>
				<a href="/i/{i.id}?tab=archivos">
					<WorldThumb instance={i} />
					<span class="txt"><strong>{i.name}</strong><span class="muted">{i.template_name}</span></span>
					<span class="go">{t('sec.files.open')}</span>
				</a>
			</li>
		{/each}
	</ul>
</SectionPage>

<style>
	ul {
		display: grid;
		gap: 10px;
		margin: 0;
		padding: 0;
		list-style: none;
	}
	a {
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		gap: 12px;
		padding: 10px 12px;
		border: 2px solid var(--edge);
		border-radius: var(--r-card);
		background: var(--card);
		color: var(--text);
		text-decoration: none;
	}
	a:hover {
		border-color: var(--accent);
		text-decoration: none;
	}
	.txt {
		display: grid;
		flex: 1 1 140px;
		min-width: 0;
		overflow-wrap: anywhere;
		font-size: 14px;
	}
	.txt strong {
		font-size: 16px;
	}
	.go {
		font-family: var(--display);
		font-size: 20px;
		color: var(--accent-text);
	}
</style>
