<script lang="ts">
	import Help from '../Help.svelte';
	import ArrowSquareOut from 'phosphor-svelte/lib/ArrowSquareOut';
	import ShieldWarning from 'phosphor-svelte/lib/ShieldWarning';
	import { api } from '#lib/api.ts';
	import { t, type MessageKey } from '#lib/i18n/index.ts';
	import { can, errorMessage, toast } from '#lib/stores.svelte.ts';
	import type { Instance } from '#lib/types.ts';
	import type { McAccess } from '#lib/minecraft/types.ts';
	import PlayitCard from '../PlayitCard.svelte';
	import NetTabs from './NetTabs.svelte';

	let { inst, access, onaccess, ongate }: { inst: Instance; access: McAccess; onaccess: (a: McAccess) => void; ongate: () => void } = $props();

	let playit = $state<string | null>(null);
	async function savePlayit(e: Event) {
		e.preventDefault();
		try {
			onaccess(await api.mcPlayit(inst.id, (playit ?? access.playit ?? '').trim()));
			playit = null;
			toast(t('mc.net.g.playitSaved'));
		} catch (err) {
			toast(errorMessage(err), 'error');
		}
	}
	async function copy(text: string) {
		try {
			await navigator.clipboard.writeText(text);
			toast(t('mc.copied'));
		} catch {
			toast(t('console.copyFail'), 'error');
		}
	}

	/** Guía estática: no lleva ningún dato del usuario en ningún enlace. */
	let way = $state('home');
	const port = $derived(access.port || 25565);
	const steps = (prefix: string, n: number) => Array.from({ length: n }, (_, i) => `${prefix}${i + 1}` as MessageKey);
</script>

<section class="block" aria-labelledby="n-open">
	<div class="head">
		<div class="shead"><h3 id="n-open">{t('mc.net.openH')}</h3><Help topic={t('mc.net.openH')} text={t('mc.net.openHelp')} /></div>
	</div>

	<NetTabs
		prefix="way"
		label={t('mc.net.g.label')}
		bind:value={way}
		items={[
			{ key: 'home', label: t('mc.net.g.home') },
			{ key: 'playit', label: t('mc.net.g.playit') },
			{ key: 'vpn', label: t('mc.net.g.vpn') }
		]}
	/>

	<div id="way-panel" role="tabpanel" aria-labelledby="way-{way}" class="guide">
		{#if way === 'home'}
			<p>{t('mc.net.g.homeIntro')}</p>
			{#if access.mode === 'open'}
				<div class="note warn">
					<p>{t('mc.net.g.homeOpen')}</p>
					<button class="btn sm" onclick={ongate}>{t('mc.net.g.homeOpenGo')}</button>
				</div>
			{/if}
			<ol>
				{#each steps('mc.net.g.home', 5) as k (k)}<li>{t(k, { port })}</li>{/each}
			</ol>
			<p class="hint">{t('mc.net.g.homeOnly')}</p>
			<div class="shead"><span class="hint">{t('mc.net.g.more')}</span><Help topic={t('mc.net.g.more')}><p>{t('mc.net.g.homeCgnat')}</p><p>{t('mc.net.g.foot')}</p></Help></div>
		{:else if way === 'playit'}
			<p>{t('mc.net.g.playitIntro')}</p>
			<div class="note bad warnbox" role="note">
				<ShieldWarning size={20} weight="fill" />
				<div>
					<strong>{t('mc.net.g.playitWarnH')}</strong>
					<p>{t('mc.net.g.playitWarn')}</p>
				</div>
			</div>
			{#if can.owns(inst)}<PlayitCard id={inst.id} {port} />{/if}
			<details>
				<summary>{t('mc.net.g.playitManual')}</summary>
				<ol>
					{#each steps('mc.net.g.playit', 3) as k (k)}<li>{t(k, { port })}</li>{/each}
				</ol>
				{#if can.owns(inst)}
					<form class="paste" onsubmit={savePlayit}>
						<label for="pl-addr">{t('mc.net.g.playitField')}</label>
						<input id="pl-addr" class="input mono" value={playit ?? access.playit ?? ''} oninput={(e) => (playit = e.currentTarget.value)} placeholder="nombre.playit.gg:12345" maxlength="100" autocomplete="off" autocapitalize="off" spellcheck="false" />
						<button class="btn sm" type="submit">{t('mc.net.g.save')}</button>
					</form>
				{/if}
			</details>
			{#if access.playit}
				<p><span class="mono">{access.playit}</span> <button class="btn sm ghost" onclick={() => copy(access.playit!)}>{t('mc.ov.copy')}</button></p>
			{/if}
			<p class="hint">{t('mc.net.g.playitAdvice')}</p>
			<a class="btn sm ext" href="https://playit.gg" target="_blank" rel="noopener noreferrer">{t('mc.net.g.playitLink')}<ArrowSquareOut size={14} /></a>
		{:else}
			<p>{t('mc.net.g.vpnIntro')}</p>
			<div class="note warn" role="note"><p>{t('mc.net.g.vpnWarn')}</p></div>
			{#if access.tailscale}
				<p>{t('mc.net.g.vpnFound')} <span class="mono">{access.tailscale}</span> <button class="btn sm ghost" onclick={() => copy(access.tailscale!)}>{t('mc.ov.copy')}</button></p>
			{:else}
				<p class="hint">{t('mc.net.g.vpnMissing')}</p>
			{/if}
			<ol>
				{#each steps('mc.net.g.vpn', 3) as k (k)}<li>{t(k, { port })}</li>{/each}
			</ol>
			<div class="shead"><span class="hint">{t('mc.net.g.more')}</span><Help topic={t('mc.net.g.more')}><p>{t('mc.net.g.vpnNote')}</p><p>{t('mc.net.g.foot')}</p></Help></div>
			<a class="btn sm ext" href="https://tailscale.com/download" target="_blank" rel="noopener noreferrer">{t('mc.net.g.vpnLinkA')}<ArrowSquareOut size={14} /></a>
		{/if}
	</div>
</section>

<style>
	.block {
		display: grid;
		gap: 14px;
	}
	.head {
		display: grid;
		gap: 4px;
	}
	.guide {
		display: grid;
		gap: 14px;
		padding: 18px 20px;
		border: 1px solid var(--rule);
		border-radius: var(--r-card);
		background: var(--well);
		font-size: 14px;
		line-height: 1.55;
		justify-items: start;
	}
	.guide > * {
		max-width: 62ch;
	}
	ol {
		margin: 0;
		padding-left: 22px;
		display: grid;
		gap: 8px;
	}
	ol li::marker {
		color: var(--dim);
		font-family: var(--mono);
	}
	.note p + .btn {
		margin-top: 10px;
	}
	.warnbox {
		display: flex;
		gap: 12px;
		align-items: flex-start;
		color: var(--text);
	}
	.warnbox :global(svg) {
		flex: none;
		color: var(--bad-text);
		margin-top: 2px;
	}
	.warnbox strong {
		display: block;
		margin-bottom: 2px;
		color: var(--bad-text);
	}
	.warnbox p {
		color: var(--muted);
	}
	.ext {
		text-decoration: none;
	}
	.paste {
		display: flex;
		gap: 8px;
		align-items: center;
		flex-wrap: wrap;
	}
</style>
