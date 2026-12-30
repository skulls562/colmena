<script lang="ts">
	import ArrowSquareOut from 'phosphor-svelte/lib/ArrowSquareOut';
	import DeviceMobile from 'phosphor-svelte/lib/DeviceMobile';
	import { api } from '#lib/api.ts';
	import { t } from '#lib/i18n/index.ts';
	import { detectedIp, isHomeIPv4, isNamedSite, panelUrl } from '#lib/phone.ts';
	import Dialog from './Dialog.svelte';
	import QrCode from './QrCode.svelte';

	/** Guía «Úsalo en el celular». `server` es una instancia de Minecraft de la que sacar las direcciones del equipo. */
	let { server = '' }: { server?: string } = $props();

	let open = $state(false);
	let tailscale = $state('');
	let gameAddress = $state('');
	let typed = $state<string | null>(null);

	// La guía solo se abre en el navegador; en el servidor de compilación no hay `location`.
	const here = typeof location === 'undefined' ? { protocol: 'http:', hostname: '', port: '', origin: '' } : location;
	const port = here.port || '8420';
	const named = isNamedSite(here.protocol, here.hostname);
	const onNetwork = isHomeIPv4(here.hostname);
	const secure = here.protocol === 'https:';

	const found = $derived(detectedIp(here.hostname, gameAddress));
	const ip = $derived((typed ?? found).trim());
	const url = $derived(named ? here.origin : isHomeIPv4(ip) ? panelUrl(ip, here.protocol, here.port) : '');

	function show() {
		open = true;
		if (!server) return;
		api.mcAccess(server).then((a) => (tailscale = a.tailscale ?? ''), () => {});
		api.mcOverview(server).then((o) => (gameAddress = o.address.java ?? ''), () => {});
	}
</script>

<button type="button" class="btn" onclick={show}><DeviceMobile size={18} />{t('phone.open')}</button>

{#snippet scan()}
	<div class="scan">
		<QrCode value={url} label={t('phone.scan.qrLabel', { url })} />
		<div>
			<code class="url">{url}</code>
			<p class="dim">{t('phone.scan.qr')}</p>
		</div>
	</div>
{/snippet}

<Dialog bind:open label={t('phone.open')}>
	<div class="box">
		<h2>{t('phone.open')}</h2>

		{#if named}
			<p>{t('phone.ready')}</p>
			{#if here.hostname.endsWith('.ts.net')}<p class="note">{t('phone.readyTs')}</p>{/if}
			{@render scan()}
		{:else}
			<p>{t('phone.lead')}</p>

			<section>
				<h3>{t('phone.open.title')}</h3>
				{#if onNetwork}
					<p class="note">{t('phone.open.done')}</p>
				{:else}
					<p class="note warn">{t('phone.open.why')}</p>
					<h4>{t('phone.open.installed')}</h4>
					<ol>
						<li>{t('phone.open.installed1')}</li>
						<li>{t('phone.open.installed2')}</li>
					</ol>
					<details>
						<summary>{t('phone.open.other')}</summary>
						<p>{t('phone.open.portable')}</p>
						<code>--listen 0.0.0.0:{port}</code>
						<p>{t('phone.open.user')}</p>
						<code>"%LOCALAPPDATA%\Programs\Colmena\colmena-app.exe" --listen 0.0.0.0:{port}</code>
						<p>{t('phone.open.prompt')}</p>
						<p>{t('phone.open.linux', { port })}</p>
					</details>
				{/if}
			</section>

			<section>
				<h3>{t('phone.scan.title')}</h3>
				<p>{t('phone.scan.same')}</p>
				{#if !onNetwork}
					<label class="field">
						<span>{t('phone.scan.ip')}</span>
						<input class="input mono" inputmode="decimal" autocomplete="off" spellcheck="false" placeholder="192.168.1.20" value={typed ?? found} oninput={(e) => (typed = e.currentTarget.value)} />
					</label>
					{#if ip && !url}
						<p class="note warn" role="status">{t('phone.scan.bad')}</p>
					{:else}
						<p class="dim">{found && typed === null ? t('phone.scan.found') : t('phone.scan.howto')}</p>
					{/if}
				{/if}
				{#if url}{@render scan()}{/if}
				<p>{t('phone.scan.login')}</p>
			</section>

			<details>
				<summary>{t('phone.blocked.title')}</summary>
				<ul>
					<li>{t('phone.blocked.wifi')}</li>
					<li>{t('phone.blocked.private')}</li>
					<li>{t('phone.blocked.games')}</li>
					<li>{t('phone.blocked.cancel')}</li>
					<li>{t('phone.blocked.other')}</li>
					<li>{t('phone.blocked.ip')}</li>
				</ul>
			</details>

			<details>
				<summary>{t('phone.cert.title')}</summary>
				{#if secure}
					<p>{t('phone.cert.https')}</p>
					<p class="note warn">{t('phone.cert.check', { url: `https://127.0.0.1:${port}` })}</p>
					<ul>
						<li>{t('phone.cert.ios')}</li>
						<li>{t('phone.cert.android')}</li>
					</ul>
				{:else}
					<p>{t('phone.cert.http')}</p>
				{/if}
			</details>
		{/if}

		<details open={named}>
			<summary>{t('phone.home.title')}</summary>
			{#if !named}<p>{t('phone.home.wifi')}</p>{/if}
			<ul>
				<li>{t('phone.ios')}</li>
				<li>{t('phone.android')}</li>
			</ul>
			<p>{t('phone.home.push')}</p>
		</details>

		{#if !named}
			<details>
				<summary>{t('phone.out.title')}</summary>
				<p>{t('phone.out.no')}</p>
				<p>{t('phone.out.ts')}</p>
				{#if tailscale}<p class="note">{t('phone.found', { ip: tailscale })}</p>{/if}
				<ol>
					<li>{t('phone.s1')} <a href="https://tailscale.com/download" target="_blank" rel="noopener noreferrer">{t('phone.get')}<ArrowSquareOut size={14} /></a></li>
					<li>{t('phone.s2')}<code>tailscale serve --bg {port}</code></li>
					<li>{t('phone.s3')}<code>& "C:\Program Files\Colmena\colmena.exe" serve --public-url https://….ts.net --trust-proxy</code><small>{t('phone.s3other')}</small></li>
					<li>{t('phone.s4')}</li>
				</ol>
				<p>{t('phone.out.play')}</p>
			</details>
		{/if}

		<div class="row">
			<button class="btn sm ghost" type="button" onclick={() => (open = false)}>{t('common.close')}</button>
		</div>
	</div>
</Dialog>

<style>
	.box {
		display: grid;
		grid-template-columns: minmax(0, 1fr);
		gap: 14px;
		padding: 22px;
		font-size: 14px;
		overflow-wrap: anywhere;
	}
	section,
	details {
		border-top: 2px solid var(--rule);
		padding-top: 12px;
	}
	section {
		display: grid;
		grid-template-columns: minmax(0, 1fr);
		gap: 10px;
	}
	h3 {
		font-size: 20px;
		font-weight: 400;
	}
	h4,
	summary {
		font-size: 15px;
		font-weight: 600;
	}
	h4,
	ol,
	ul,
	p {
		margin: 0;
	}
	summary {
		cursor: pointer;
		min-height: 32px;
		align-content: center;
	}
	details > :global(:not(summary)) {
		margin-top: 8px;
	}
	ol,
	ul {
		display: grid;
		grid-template-columns: minmax(0, 1fr);
		gap: 8px;
		padding-left: 22px;
		list-style: revert;
	}
	code {
		display: block;
		margin-top: 6px;
		padding: 8px 10px;
		border-radius: var(--r-ctl);
		background: var(--control);
		font-family: var(--mono);
		font-size: 13px;
		user-select: all;
	}
	small {
		display: block;
		margin-top: 6px;
		color: var(--dim);
	}
	.field {
		display: grid;
		gap: 4px;
	}
	.dim {
		color: var(--dim);
	}
	.scan {
		display: grid;
		grid-template-columns: minmax(0, 1fr);
		justify-items: center;
		gap: 10px;
		text-align: center;
	}
	.url {
		display: inline-block;
		margin: 0 0 6px;
		font-size: 15px;
	}
	.row {
		display: flex;
		justify-content: flex-end;
	}
</style>
