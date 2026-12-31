<script lang="ts">
	import { onMount } from 'svelte';
	import { api } from '#lib/api.ts';
	import { t } from '#lib/i18n/index.ts';
	import { accessAlerts, setPending } from '#lib/minecraft/accessAlerts.svelte.ts';
	import type { AccessList, AccessSession, McAccess } from '#lib/minecraft/types.ts';
	import { errorMessage } from '#lib/stores.svelte.ts';
	import type { Instance } from '#lib/types.ts';
	import EmptyState from '../EmptyState.svelte';
	import McAccessMode from './McAccessMode.svelte';
	import McAllowed from './McAllowed.svelte';
	import McInvites from './McInvites.svelte';
	import McOpenGuide from './McOpenGuide.svelte';
	import McRelay from './McRelay.svelte';
	import NetTabs from './NetTabs.svelte';

	let { inst }: { inst: Instance } = $props();

	let access = $state<McAccess | null>(null);
	let list = $state<AccessList>({ allowed: [], denied: [] });
	let sessions = $state<AccessSession[]>([]);
	let error = $state<string | null>(null);
	let view = $state('who');

	const live = $derived(accessAlerts.pending[inst.id] ?? 0);

	function setAccess(a: McAccess) {
		access = a;
		setPending(inst.id, a.pending);
	}

	/** Lo que cambia con el tiempo. `quiet` evita el parpadeo y calla los fallos de las lecturas repetidas. */
	async function load(quiet = false) {
		try {
			const [a, l, s] = await Promise.all([api.mcAccess(inst.id), api.mcAccessAllowed(inst.id), api.mcAccessSessions(inst.id, 50)]);
			setAccess(a);
			list = l;
			sessions = s;
			error = null;
		} catch (e) {
			if (quiet && access) return;
			error = errorMessage(e);
		}
	}
	onMount(() => {
		load();
		const timer = setInterval(() => document.visibilityState === 'visible' && load(true), 10_000);
		return () => clearInterval(timer);
	});

	// El aviso en vivo trae un número nuevo: si no coincide con lo que se ve, se vuelve a leer.
	$effect(() => {
		if (access && live !== access.pending) load(true);
	});
</script>

{#if error && !access}
	<EmptyState tone="error" title={t('mc.net.errorTitle')} body={error}><button class="btn" onclick={() => load()}>{t('common.retry')}</button></EmptyState>
{:else if !access}
	<div class="skeleton" style="height:260px"></div>
{:else}
	<div class="net">
		<NetTabs
			prefix="net"
			label={t('mc.net.tabs')}
			bind:value={view}
			items={[
				{ key: 'who', label: t('mc.net.tabWho') },
				{ key: 'open', label: t('mc.net.tabOpen') }
			]}
		/>
		<div id="net-panel" role="tabpanel" aria-labelledby="net-{view}" class="panel">
			{#if view === 'who'}
				<McAccessMode {inst} {access} onaccess={setAccess} />
				{#if access.pending > 0}
					<p class="note" role="status">{t('mc.net.banner', { n: access.pending })} <a href="?tab=jugadores" data-sveltekit-replacestate data-sveltekit-noscroll>{t('mc.net.review')}</a></p>
				{/if}
				<McAllowed {inst} {list} {sessions} reload={() => load(true)} />
				<McInvites {inst} {access} reload={() => load(true)} />
			{:else}
				<McOpenGuide {inst} {access} onaccess={setAccess} ongate={() => (view = 'who')} />
				<McRelay {inst} {access} onaccess={setAccess} />
			{/if}
		</div>
	</div>
{/if}

<style>
	.net {
		display: grid;
		gap: 24px;
		max-width: 760px;
	}
	.panel {
		display: grid;
		gap: 40px;
	}
</style>
