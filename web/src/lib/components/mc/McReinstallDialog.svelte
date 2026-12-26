<!-- Refero: sin bloque copiado (mismo marco que ConfirmDialog). -->
<script lang="ts">
	import { t } from '#lib/i18n/index.ts';
	import { softwareName, type ReinstallChange } from '#lib/minecraft/reinstall.ts';
	import Dialog from '../Dialog.svelte';

	let {
		open = $bindable(false),
		change,
		onconfirm
	}: { open: boolean; change: ReinstallChange | null; onconfirm: (backup: boolean) => void } = $props();

	let backup = $state(true);
	$effect(() => {
		if (open) backup = true;
	});

	const names = $derived.by(() => {
		if (!change) return { from: '', to: '' };
		const label = (x: ReinstallChange['from']) =>
			change.software && change.version
				? `${softwareName(x.software)} ${x.version}`
				: change.software
					? softwareName(x.software)
					: `Minecraft ${x.version}`;
		return { from: label(change.from), to: label(change.to) };
	});
	const title = $derived(t('mc.re.title', names));
</script>

<Dialog bind:open label={title}>
	{#if change}
		<form
			class="box"
			onsubmit={(e) => {
				e.preventDefault();
				open = false;
				onconfirm(backup);
			}}
		>
			<h2>{title}</h2>
			<p class="muted">{t('mc.re.body')}</p>
			{#if change.loses === 'mods'}<p class="note warn">{t('mc.re.losesMods', { from: softwareName(change.from.software), to: softwareName(change.to.software) })}</p>{/if}
			{#if change.loses === 'plugins'}<p class="note warn">{t('mc.re.losesPlugins', { from: softwareName(change.from.software), to: softwareName(change.to.software) })}</p>{/if}
			{#if change.downgrade}<p class="note bad">{t('mc.re.downgrade')}</p>{:else if change.version}<p class="note">{t('mc.re.upgrade')}</p>{/if}
			<label class="check"><input type="checkbox" bind:checked={backup} /><span>{t('mc.re.backup')}</span></label>
			<div class="row">
				<button type="button" class="btn" onclick={() => (open = false)}>{t('common.cancel')}</button>
				<button type="submit" class="btn primary">{t('mc.re.confirm')}</button>
			</div>
		</form>
	{/if}
</Dialog>

<style>
	.box {
		display: grid;
		grid-template-columns: minmax(0, 1fr);
		gap: 14px;
		padding: 22px;
		overflow-wrap: anywhere;
	}
	.row {
		display: flex;
		justify-content: flex-end;
		flex-wrap: wrap;
		gap: 8px;
		margin-top: 4px;
	}
</style>
