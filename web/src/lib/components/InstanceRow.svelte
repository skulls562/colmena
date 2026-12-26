<script lang="ts">
	import { formatMb } from '#lib/format.ts';
	import { t } from '#lib/i18n/index.ts';
	import type { Instance } from '#lib/types.ts';
	import QuickAction from './QuickAction.svelte';
	import StateLabel from './StateLabel.svelte';

	let { instance }: { instance: Instance } = $props();
	const live = $derived(instance.state === 'running');
</script>

<div class="row" data-state={instance.state}>
	<span class="edge" aria-hidden="true"></span>
	<div class="id">
		<a href="/i/{instance.id}" class="name">{instance.name}</a>
		<span class="mono dim sub">{instance.template_name}</span>
	</div>
	<div class="st"><StateLabel state={instance.state} install={instance.install.status} asleep={instance.asleep} /></div>
	<div class="mono num"><span class="sr-only">{t('field.players')}</span>{instance.players}{#if instance.players_max}<span class="dim">/{instance.players_max}</span>{/if}</div>
	<div class="mono num hide-sm"><span class="sr-only">{t('field.cpu')}</span>{live ? `${Math.round(instance.cpu)}%` : '-'}</div>
	<div class="mono num hide-sm"><span class="sr-only">{t('field.ram')}</span>{live ? formatMb(instance.ram_mb) : '-'}</div>
	<div class="mono num dim hide-sm">{instance.port ? `:${instance.port}` : '-'}</div>
	<div class="act"><QuickAction {instance} /></div>
</div>

<style>
	.row {
		position: relative;
		display: grid;
		grid-template-columns: minmax(0, 2.2fr) 120px 70px 60px 80px 70px 44px;
		align-items: center;
		gap: 12px;
		padding: 8px 12px 8px 20px;
		min-height: 52px;
		font-size: 13px;
		transition: background var(--t);
	}
	.row:hover {
		background: var(--control);
	}
	.edge {
		position: absolute;
		inset: 0 auto 0 0;
		width: 6px;
		background: var(--state);
	}
	.id {
		display: grid;
		min-width: 0;
	}
	.name {
		color: var(--text);
		font-size: 14px;
		font-weight: 500;
		overflow: hidden;
		text-overflow: ellipsis;
		white-space: nowrap;
		min-height: 20px;
	}
	.name::after {
		content: '';
		position: absolute;
		inset: 0;
	}
	.name:hover {
		text-decoration: none;
	}
	.sub {
		font-size: 12px;
	}
	.num {
		text-align: right;
	}
	.act {
		position: relative;
		z-index: 1;
		display: flex;
		justify-content: flex-end;
	}
	@media (max-width: 760px) {
		.row {
			grid-template-columns: minmax(0, 1fr) auto 44px;
			grid-template-areas: 'id num act' 'st st st';
			row-gap: 2px;
			padding-block: 8px;
		}
		.id {
			grid-area: id;
		}
		.st {
			grid-area: st;
		}
		.num:not(.hide-sm) {
			grid-area: num;
		}
		.act {
			grid-area: act;
		}
		.hide-sm {
			display: none;
		}
	}
</style>
