<script lang="ts">
	import ArrowSquareOut from 'phosphor-svelte/lib/ArrowSquareOut';
	import ShieldWarning from 'phosphor-svelte/lib/ShieldWarning';
	import { t, type MessageKey } from '#lib/i18n/index.ts';
	import type { McAccess } from '#lib/minecraft/types.ts';
	import NetTabs from './NetTabs.svelte';

	let { access, ongate }: { access: McAccess; ongate: () => void } = $props();

	/** Guía estática: no lleva ningún dato del usuario en ningún enlace. */
	let way = $state('home');
	const port = $derived(access.port || 25565);
	const steps = (prefix: string, n: number) => Array.from({ length: n }, (_, i) => `${prefix}${i + 1}` as MessageKey);
</script>

<section class="block" aria-labelledby="n-open">
	<div class="head">
		<h3 id="n-open">{t('mc.net.openH')}</h3>
		<p class="hint">{t('mc.net.openHelp')}</p>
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
			<p class="hint">{t('mc.net.g.homeCgnat')}</p>
		{:else if way === 'playit'}
			<p>{t('mc.net.g.playitIntro')}</p>
			<div class="note bad warnbox" role="note">
				<ShieldWarning size={20} weight="fill" />
				<div>
					<strong>{t('mc.net.g.playitWarnH')}</strong>
					<p>{t('mc.net.g.playitWarn')}</p>
				</div>
			</div>
			<ol>
				{#each steps('mc.net.g.playit', 3) as k (k)}<li>{t(k, { port })}</li>{/each}
			</ol>
			<p class="hint">{t('mc.net.g.playitAdvice')}</p>
			<a class="btn sm ext" href="https://playit.gg" target="_blank" rel="noopener noreferrer">{t('mc.net.g.playitLink')}<ArrowSquareOut size={14} /></a>
		{:else}
			<p>{t('mc.net.g.vpnIntro')}</p>
			<ol>
				{#each steps('mc.net.g.vpn', 3) as k (k)}<li>{t(k, { port })}</li>{/each}
			</ol>
			<p class="hint">{t('mc.net.g.vpnNote')}</p>
			<div class="links">
				<a class="btn sm ext" href="https://tailscale.com" target="_blank" rel="noopener noreferrer">{t('mc.net.g.vpnLinkA')}<ArrowSquareOut size={14} /></a>
				<a class="btn sm ext" href="https://zerotier.com" target="_blank" rel="noopener noreferrer">{t('mc.net.g.vpnLinkB')}<ArrowSquareOut size={14} /></a>
			</div>
		{/if}
		<p class="hint foot">{t('mc.net.g.foot')}</p>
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
	.links {
		display: flex;
		gap: 8px;
		flex-wrap: wrap;
	}
	.foot {
		margin-top: 4px;
	}
</style>
