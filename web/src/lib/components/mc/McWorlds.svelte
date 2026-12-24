<script lang="ts">
	import Copy from 'phosphor-svelte/lib/Copy';
	import { onMount } from 'svelte';
	import { api } from '#lib/api.ts';
	import { formatBytes } from '#lib/format.ts';
	import { t } from '#lib/i18n/index.ts';
	import type { McWorld } from '#lib/minecraft/types.ts';
	import { can, errorMessage, toast } from '#lib/stores.svelte.ts';
	import type { Instance } from '#lib/types.ts';
	import ComingSoon from '../ComingSoon.svelte';
	import ConfirmDialog from '../ConfirmDialog.svelte';
	import EmptyState from '../EmptyState.svelte';

	let { inst }: { inst: Instance } = $props();
	let worlds = $state<McWorld[] | null>(null);
	let fallback = $state(false);
	let error = $state<string | null>(null);
	let reset = $state({ open: false });

	async function load() {
		try {
			worlds = await api.mcWorlds(inst.id);
			fallback = false;
		} catch (e) {
			// Sin ese endpoint en el servidor, se enseña el mundo del resumen y las acciones quedan «Próximamente».
			const status = (e as { status?: number }).status;
			if (status === 404 || status === 501) {
				try {
					const ov = await api.mcOverview(inst.id);
					worlds = [{ name: ov.world.name, size_bytes: ov.world.size_bytes, seed: ov.world.seed, active: true, datapacks: [] }];
					fallback = true;
				} catch (e2) {
					error = errorMessage(e2);
				}
			} else error = errorMessage(e);
		}
	}
	onMount(load);

	async function copy(text: string) {
		try {
			await navigator.clipboard.writeText(text);
			toast(t('mc.copied'));
		} catch {
			toast(t('console.copyFail'), 'error');
		}
	}
	async function doReset(name: string) {
		try {
			await api.mcWorldReset(inst.id, name);
			toast(t('mc.wd.resetDone'));
			await load();
		} catch (e) {
			toast(errorMessage(e), 'error');
		}
	}
	const stopped = $derived(inst.state === 'stopped' || inst.state === 'crashed');
</script>

{#if error}
	<EmptyState tone="error" title={t('mc.wd.errorTitle')} body={error}><button class="btn" onclick={load}>{t('common.retry')}</button></EmptyState>
{:else if !worlds}
	<div class="skeleton" style="height:200px"></div>
{:else}
	<div class="wd">
		{#if fallback}<ComingSoon title={t('mc.wd.soonTitle')} body={t('mc.wd.soonBody')} />{/if}
		{#each worlds as w (w.name)}
			<section class="world">
				<div class="whead">
					<div>
						<h3>{w.name}</h3>
						<p class="muted small">{w.active ? t('mc.wd.active') : ''} · <span class="mono">{formatBytes(w.size_bytes)}</span></p>
					</div>
				</div>
				<dl>
					<div>
						<dt>{t('mc.ov.seed')}</dt>
						<dd class="mono">{w.seed ?? '-'}{#if w.seed} <button class="btn sm icon ghost" aria-label={t('mc.ov.copySeed')} onclick={() => copy(w.seed!)}><Copy size={14} /></button>{/if}</dd>
					</div>
					<div>
						<dt>{t('mc.wd.datapacks')}</dt>
						<dd>{#if w.datapacks.length}{w.datapacks.join(', ')}{:else}<span class="dim">{fallback ? t('mc.wd.unknown') : t('mc.wd.noDatapacks')}</span>{/if}</dd>
					</div>
				</dl>
				<div class="acts">
					<div class="act">
						<div><strong>{t('mc.wd.upload')}</strong><p class="hint">{t('mc.wd.uploadHelp')}</p></div>
						<button class="btn sm" disabled aria-describedby="soon-up">{t('mc.wd.soon')}</button><span id="soon-up" class="sr-only">{t('mc.wd.soonBody')}</span>
					</div>
					<div class="act">
						<div><strong>{t('mc.wd.addPack')}</strong><p class="hint">{t('mc.wd.addPackHelp')}</p></div>
						<button class="btn sm" disabled aria-describedby="soon-dp">{t('mc.wd.soon')}</button><span id="soon-dp" class="sr-only">{t('mc.wd.soonBody')}</span>
					</div>
					<div class="act danger">
						<div>
							<strong>{t('mc.wd.reset')}</strong>
							<p class="hint">{t('mc.wd.resetHelp')}</p>
							{#if !stopped && !fallback}<p class="warnt">{t('mc.wd.stopFirst')}</p>{/if}
						</div>
						<button class="btn sm danger" disabled={fallback || !stopped || !can.admin} onclick={() => (reset = { open: true })}>{fallback ? t('mc.wd.soon') : t('mc.wd.resetBtn')}</button>
					</div>
				</div>
				<ConfirmDialog
					bind:open={reset.open}
					title={t('mc.wd.resetTitle', { name: w.name })}
					body={t('mc.wd.resetBody')}
					confirmLabel={t('mc.wd.resetBtn')}
					requireText={w.name}
					onconfirm={() => doReset(w.name)}
				/>
			</section>
		{/each}
	</div>
{/if}

<style>
	.wd {
		display: grid;
		gap: 20px;
		max-width: 760px;
	}
	.world {
		display: grid;
		gap: 12px;
	}
	h3 {
		font-size: 18px;
	}
	.small {
		font-size: 13px;
	}
	dl {
		margin: 0;
		display: grid;
		border-top: 1px solid var(--rule);
	}
	dl > div {
		display: flex;
		justify-content: space-between;
		gap: 16px;
		align-items: center;
		padding: 10px 0;
		border-bottom: 1px solid var(--rule);
		font-size: 14px;
	}
	dt {
		color: var(--dim);
	}
	dd {
		margin: 0;
		text-align: right;
		overflow-wrap: anywhere;
	}
	.acts {
		display: grid;
		border: 1px solid var(--rule);
		border-radius: var(--r-tile);
		background: var(--well);
		overflow: hidden;
	}
	.act {
		display: flex;
		justify-content: space-between;
		align-items: center;
		gap: 16px;
		padding: 14px 16px;
		border-bottom: 1px solid var(--rule);
	}
	.act:last-child {
		border-bottom: 0;
	}
	.act strong {
		font-weight: 500;
		font-size: 14px;
	}
	.act.danger strong {
		color: var(--bad-text);
	}
	.warnt {
		font-size: 13px;
		color: var(--warn-text);
		margin-top: 2px;
	}
</style>
