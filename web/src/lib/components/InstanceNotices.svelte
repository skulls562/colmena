<script lang="ts">
	import { api } from '#lib/api.ts';
	import { t, tInstanceError, tInstanceWarning, tSavedError, tTaskStep } from '#lib/i18n/index.ts';
	import { can, errorMessage, toast, upsertInstance } from '#lib/stores.svelte.ts';
	import type { Instance } from '#lib/types.ts';

	/** `noCrash`: el Resumen ya explica la caída en sus alertas; aquí no se repite. */
		let { inst, restoringNow = false, noCrash = false }: { inst: Instance; restoringNow?: boolean; noCrash?: boolean } = $props();
	const installing = $derived(inst.install.status === 'pending' || inst.install.status === 'installing');

	async function retryInstall() {
		try {
			upsertInstance(await api.instanceAction(inst.id, 'install'));
		} catch (e) {
			toast(errorMessage(e), 'error');
		}
	}
</script>

{#if installing || inst.install.status === 'failed'}
	<section class="notice" class:bad={inst.install.status === 'failed'} role={inst.install.status === 'failed' ? 'alert' : 'status'}>
		<div>
			<h2>{inst.install.status === 'failed' ? t('install.failedTitle') : t('install.title')}</h2>
			<p class="muted">{inst.install.status === 'failed' ? tSavedError(inst.install) || t('install.failedBody') : tTaskStep(inst.install) || t('install.wait')}</p>
		</div>
		{#if installing}<span class="indet" aria-hidden="true"></span>{/if}
		{#if inst.install.status === 'failed' && can.admin}<button class="btn" onclick={retryInstall}>{t('install.retry')}</button>{/if}
	</section>
{/if}
{#if !noCrash && inst.state === 'crashed' && (inst.last_error || inst.exit_code !== null)}
	{@const instErr = tInstanceError(inst)}
	<section class="notice bad" role="alert">
		<div>
			<h2>{t('detail.crashedTitle')}</h2>
			<p class="muted">{instErr || t('detail.exitCode', { n: inst.exit_code ?? 0 })}{#if instErr && inst.exit_code !== null}{' '}<span class="mono dim">{t('detail.exitCode', { n: inst.exit_code })}</span>{/if}</p>
		</div>
	</section>
{/if}
{#if restoringNow}
	<section class="notice" role="status">
		<div>
			<h2>{t('detail.restoringTitle')}</h2>
			<p class="muted">{t('detail.restoringBody')}</p>
		</div>
		<span class="indet" aria-hidden="true"></span>
	</section>
{/if}
{#each inst.warnings as w, i (i)}
	<p class="warn-line" role="status">{tInstanceWarning(w, inst.warning_codes?.[i])}</p>
{/each}

<style>
	.notice {
		display: flex;
		align-items: center;
		justify-content: space-between;
		gap: 16px;
		flex-wrap: wrap;
		padding: 14px 16px;
		margin-bottom: 14px;
		border: 1px solid var(--rule);
		border-left: 3px solid var(--accent);
		border-radius: var(--r-card);
		background: var(--card);
	}
	.notice.bad {
		border-left-color: var(--bad);
	}
	.notice > div {
		min-width: 0;
		overflow-wrap: anywhere;
	}
	.notice p {
		font-size: 13px;
		margin-top: 2px;
	}
	.indet {
		flex: 1 1 140px;
		max-width: 260px;
		height: 4px;
		border-radius: 2px;
		background: linear-gradient(90deg, var(--rule) 30%, var(--accent) 50%, var(--rule) 70%);
		background-size: 200% 100%;
		animation: shimmer 1.6s linear infinite;
	}
	.warn-line {
		margin: 0 0 8px;
		padding: 8px 12px;
		font-size: 13px;
		color: var(--warn-text);
		border: 1px solid color-mix(in srgb, var(--warn-text) 30%, transparent);
		border-radius: var(--r-ctl);
		background: color-mix(in srgb, var(--warn-text) 5%, transparent);
	}
</style>
