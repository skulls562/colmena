<script lang="ts">
	// Solicitudes de entrada, en Jugadores. Lee lo suyo y no ocupa sitio si no hay portería ni nadie esperando.
	import { onMount } from 'svelte';
	import { api } from '#lib/api.ts';
	import { t } from '#lib/i18n/index.ts';
	import { sortRequests } from '#lib/minecraft/access.ts';
	import { accessAlerts, setPending } from '#lib/minecraft/accessAlerts.svelte.ts';
	import type { AccessRequest, McAccess } from '#lib/minecraft/types.ts';
	import { errorMessage } from '#lib/stores.svelte.ts';
	import type { Instance } from '#lib/types.ts';
	import McRequests from './McRequests.svelte';

	let { inst }: { inst: Instance } = $props();

	let access = $state<McAccess | null>(null);
	let requests = $state<AccessRequest[]>([]);
	let error = $state<string | null>(null);

	const live = $derived(accessAlerts.pending[inst.id] ?? 0);

	function setRequests(r: AccessRequest[]) {
		requests = sortRequests(r);
		if (access) access = { ...access, pending: r.length };
		setPending(inst.id, r.length);
	}
	async function load() {
		try {
			const [a, r] = await Promise.all([api.mcAccess(inst.id), api.mcAccessRequests(inst.id)]);
			access = a;
			requests = sortRequests(r);
			setPending(inst.id, a.pending);
			error = null;
		} catch (e) {
			error = errorMessage(e);
		}
	}
	onMount(() => {
		load();
		const timer = setInterval(() => document.visibilityState === 'visible' && load(), 10_000);
		return () => clearInterval(timer);
	});

	// El aviso en vivo trae un número nuevo: si no coincide con lo que se ve, se vuelve a leer.
	$effect(() => {
		if (access && live !== requests.length && live !== access.pending) load();
	});
</script>

{#if access && (access.mode === 'gate' || requests.length > 0)}
	<McRequests {inst} {access} {requests} onrequests={setRequests} reload={load} />
{:else if error && !access}
	<p class="note bad" role="alert">{error} <button class="btn sm" onclick={load}>{t('common.retry')}</button></p>
{/if}
