<script lang="ts">
	import { onMount } from 'svelte';
	import { api } from '#lib/api.ts';
	import { t } from '#lib/i18n/index.ts';
	import { badgeText, sortRequests } from '#lib/minecraft/access.ts';
	import { accessAlerts, setPending } from '#lib/minecraft/accessAlerts.svelte.ts';
	import type { AccessList, AccessRequest, AccessSession, McAccess } from '#lib/minecraft/types.ts';
	import { isSoon } from '#lib/minecraft/soon.ts';
	import { errorMessage } from '#lib/stores.svelte.ts';
	import type { Instance } from '#lib/types.ts';
	import EmptyState from '../EmptyState.svelte';
	import McAccessMode from './McAccessMode.svelte';
	import McAllowed from './McAllowed.svelte';
	import McInvites from './McInvites.svelte';
	import McOpenGuide from './McOpenGuide.svelte';
	import McRelay from './McRelay.svelte';
	import McRequests from './McRequests.svelte';
	import NetTabs from './NetTabs.svelte';

	let { inst }: { inst: Instance } = $props();

	let access = $state<McAccess | null>(null);
	let requests = $state<AccessRequest[]>([]);
	let list = $state<AccessList>({ allowed: [], denied: [] });
	let sessions = $state<AccessSession[]>([]);
	let missing = $state(false);
	let error = $state<string | null>(null);
	let view = $state('who');

	const live = $derived(accessAlerts.pending[inst.id] ?? 0);

	function setAccess(a: McAccess) {
		access = a;
		setPending(inst.id, a.pending);
	}
	function setRequests(r: AccessRequest[]) {
		requests = sortRequests(r);
		if (access) setAccess({ ...access, pending: r.length });
	}

	/** Lo que cambia con el tiempo. `quiet` evita el parpadeo y calla los fallos de las lecturas repetidas. */
	async function load(quiet = false) {
		try {
			const [a, r, l, s] = await Promise.all([api.mcAccess(inst.id), api.mcAccessRequests(inst.id), api.mcAccessAllowed(inst.id), api.mcAccessSessions(inst.id, 50)]);
			setAccess(a);
			requests = sortRequests(r);
			list = l;
			sessions = s;
			error = null;
			missing = false;
		} catch (e) {
			if (quiet && access) return;
			if (isSoon(e)) missing = true;
			else error = errorMessage(e);
		}
	}
	onMount(() => {
		load();
		const timer = setInterval(() => document.visibilityState === 'visible' && load(true), 10_000);
		return () => clearInterval(timer);
	});

	// El aviso en vivo trae un número nuevo: si no coincide con lo que se ve, se vuelve a leer.
	$effect(() => {
		if (access && live !== requests.length && live !== access.pending) load(true);
	});
</script>

{#if missing}
	<EmptyState title={t('mc.net.missingTitle')} body={t('mc.net.missingBody')} />
{:else if error && !access}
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
				{ key: 'who', label: t('mc.net.tabWho'), badge: access.pending > 0 ? badgeText(access.pending) : undefined, badgeLabel: t('mc.net.reqCount', { n: access.pending }) },
				{ key: 'open', label: t('mc.net.tabOpen') }
			]}
		/>
		<div id="net-panel" role="tabpanel" aria-labelledby="net-{view}" class="panel">
			{#if view === 'who'}
				<McAccessMode {inst} {access} onaccess={setAccess} />
				<McRequests {inst} {access} {requests} onrequests={setRequests} reload={() => load(true)} />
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
