<script lang="ts">
	// En Windows, sin una regla del Firewall nadie de la red entra. Se pide el permiso solo, una vez, al encender
	// el primer servidor; si se rechaza, queda el botón para reintentar.
	import { api } from '#lib/api.ts';
	import { t } from '#lib/i18n/index.ts';
	import { errorMessage, instances, toast } from '#lib/stores.svelte.ts';
	import type { FirewallState } from '#lib/types.ts';

	/** Lo que tarda en leerse la explicación antes de que salga el aviso de Windows. */
	const READ_MS = 4000;

	let state_ = $state<FirewallState | null>(null);
	let asking = $state(false);
	const games = $derived(instances.list.filter((i) => i.can_sleep));
	const active = $derived(games.some((i) => i.state === 'starting' || i.state === 'running'));
	// Solo cambia cuando cambian los puertos o se enciende el primero: el sondeo de la lista no repite la consulta.
	const key = $derived(games.length ? `${games.map((i) => i.port).join()} ${active}` : '');
	const show = $derived(!!state_?.supported && !state_.allowed && (asking || state_.asked || active));
	const wait = (ms: number) => new Promise((r) => setTimeout(r, ms));

	async function check() {
		try {
			state_ = await api.hostFirewall();
		} catch {
			return; // sin respuesta no se molesta a nadie
		}
		if (state_.supported && !state_.allowed && !state_.asked && state_.local && active) await allow(READ_MS);
	}
	async function allow(delay = 0) {
		if (asking) return;
		asking = true;
		try {
			await wait(delay);
			await api.allowFirewall();
			// El aviso de Windows no contesta a nadie: se mira hasta que la regla aparezca.
			for (let i = 0; i < 12 && state_ && !state_.allowed; i++) {
				await wait(5000);
				state_ = await api.hostFirewall();
			}
		} catch (e) {
			toast(errorMessage(e), 'error');
		} finally {
			asking = false;
		}
	}
	$effect(() => {
		if (key) void check();
	});
</script>

{#if show && state_}
	<div class="page">
		<div class="note warn fw" role="status">
			<span>{asking ? t('firewall.why') : state_.local ? t('firewall.need') : `${t('firewall.need')} ${t('firewall.elsewhere')}`}</span>
			{#if state_.local}<button class="btn sm" disabled={asking} onclick={() => allow()}>{t('firewall.allow')}</button>{/if}
		</div>
	</div>
{/if}

<style>
	.fw {
		display: flex;
		align-items: center;
		justify-content: space-between;
		gap: 12px;
		flex-wrap: wrap;
	}
</style>
