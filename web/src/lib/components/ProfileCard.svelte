<script lang="ts">
	import Palette from 'phosphor-svelte/lib/Palette';
	import UserCircle from 'phosphor-svelte/lib/UserCircle';
	import { api } from '#lib/api.ts';
	import Avatar from './Avatar.svelte';
	import Panel from './Panel.svelte';
	import { t } from '#lib/i18n/index.ts';
	import { LOCALE_STORAGE_KEY, LOCALES } from '#lib/i18n/index.ts';
	import { sendImage } from '#lib/images.svelte.ts';
	import { errorMessage, instances, session, toast } from '#lib/stores.svelte.ts';
	import type { Accent, Profile } from '#lib/types.ts';

	/** Vacío es miel, el de siempre. El color de cada celda es el del acento que pone. */
	const ACCENTS: { value: Accent; name: 'miel' | Exclude<Accent, ''>; color: string }[] = [
		{ value: '', name: 'miel', color: '#ffc23d' },
		{ value: 'cesped', name: 'cesped', color: '#52a83a' },
		{ value: 'agua', name: 'agua', color: '#2f8fc4' },
		{ value: 'lava', name: 'lava', color: '#d9632b' },
		{ value: 'amatista', name: 'amatista', color: '#9a6bd6' }
	];
	const profile = $derived(session.user?.profile);
	let name = $state(session.user?.profile?.display_name ?? '');
	let busy = $state(false);

	async function run(fn: () => Promise<void>) {
		if (busy) return;
		busy = true;
		try {
			await fn();
		} catch (e) {
			toast(errorMessage(e), 'error');
		} finally {
			busy = false;
		}
	}
	const save = (b: Partial<Omit<Profile, 'avatar'>>) =>
		run(async () => {
			session.user = await api.patchProfile(b);
			toast(t('profile.saved'));
		});

	/** Sin idioma propio se vuelve a mirar el del navegador. Con uno, lo aplica el layout. */
	async function language(lang: Profile['lang']) {
		await save({ lang });
		if (!lang && session.user?.profile?.lang === '') {
			localStorage.removeItem(LOCALE_STORAGE_KEY);
			location.reload();
		}
	}
	const photo = (file: File | null) =>
		run(async () => {
			await sendImage('/api/me/avatar', file);
			session.user = await api.me();
			if (file) toast(t('profile.photoSaved'));
		});
</script>

<div class="panels">
	<Panel id="h-profile" title={t('profile.title')} lead={t('hive.profileLead')} icon={UserCircle}>
		<div class="photo">
			<span class="face"><Avatar at={profile?.avatar} size={64} /></span>
			<label class="btn sm">
				{t('profile.photoUp')}
				<input
					class="sr-only"
					type="file"
					accept="image/png,image/jpeg,image/gif"
					disabled={busy}
					onchange={(e) => {
						const file = e.currentTarget.files?.[0];
						e.currentTarget.value = '';
						if (file) photo(file);
					}}
				/>
			</label>
			{#if profile?.avatar}<button type="button" class="btn sm ghost" disabled={busy} onclick={() => photo(null)}>{t('profile.photoRemove')}</button>{/if}
		</div>

		<form
			class="formgrid"
			onsubmit={(e) => {
				e.preventDefault();
				save({ display_name: name });
			}}
		>
			<div class="field">
				<label for="pf-name">{t('profile.name')}</label>
				<div class="name">
					<input id="pf-name" class="input" bind:value={name} maxlength="40" autocomplete="nickname" aria-describedby="pf-name-h" />
					<button class="btn" disabled={busy}>{t('common.save')}</button>
				</div>
				<p id="pf-name-h" class="hint">{t('profile.nameHelp')}</p>
			</div>
		</form>
	</Panel>

	<Panel id="h-prefs" title={t('hive.prefs')} lead={t('hive.prefsLead')} icon={Palette} hue="pollen">
		<fieldset class="swatches">
			<legend>{t('profile.accent')}</legend>
			{#each ACCENTS as a (a.name)}
				<label style="--sw:{a.color}">
					<input class="sr-only" type="radio" name="accent" value={a.value} checked={(profile?.accent ?? '') === a.value} onchange={() => save({ accent: a.value })} />
					<span class="cell" aria-hidden="true"></span>
					<span>{t(`profile.accent.${a.name}`)}</span>
				</label>
			{/each}
		</fieldset>
		<div class="two">
			<div class="field">
				<label for="pf-lang">{t('lang.label')}</label>
				<select id="pf-lang" class="input" value={profile?.lang ?? ''} onchange={(e) => language(e.currentTarget.value as Profile['lang'])}>
					<option value="">{t('profile.langAuto')}</option>
					{#each LOCALES as l (l)}<option value={l}>{t(`lang.${l}`)}</option>{/each}
				</select>
			</div>
			<div class="field">
				<label for="pf-home">{t('profile.home')}</label>
				<select id="pf-home" class="input" value={profile?.home || 'library'} onchange={(e) => save({ home: e.currentTarget.value })}>
					<option value="library">{t('nav.library')}</option>
					<option value="today">{t('nav.today')}</option>
					{#each instances.list as i (i.id)}<option value="instance:{i.id}">{i.name}</option>{/each}
				</select>
			</div>
		</div>
	</Panel>
</div>

<style>
	.photo {
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		gap: 10px;
	}
	/* La foto, recortada como una celda del panal. */
	.face {
		display: grid;
		place-items: center;
		width: 64px;
		height: 72px;
		clip-path: var(--hex);
		background: color-mix(in srgb, var(--honey) 24%, var(--card));
		color: var(--honey);
	}
	.face :global(img) {
		width: 64px;
		height: 72px;
		object-fit: cover;
	}
	label.btn:focus-within {
		outline: 2px solid var(--accent);
		outline-offset: 2px;
	}
	.name {
		display: flex;
		gap: 8px;
	}
	.name .input {
		min-width: 0;
	}
	.swatches {
		display: grid;
		grid-template-columns: repeat(5, minmax(0, 1fr));
		gap: 4px;
		margin: 0;
		padding: 0;
		border: 0;
		min-width: 0;
	}
	legend {
		margin-bottom: 6px;
		padding: 0;
		font-size: 15px;
		font-weight: 700;
	}
	.swatches label {
		display: grid;
		justify-items: center;
		gap: 4px;
		min-width: 0;
		padding: 8px 2px;
		border: 2px solid transparent;
		border-radius: var(--r-ctl);
		color: var(--muted);
		font-size: 12px;
		text-align: center;
		cursor: pointer;
		overflow-wrap: anywhere;
	}
	.swatches label:hover {
		background: var(--control);
	}
	.swatches label:has(input:checked) {
		border-color: var(--sw);
		background: color-mix(in srgb, var(--sw) 14%, transparent);
		color: var(--text);
		font-weight: 700;
	}
	.swatches label:focus-within {
		outline: 2px solid var(--accent);
		outline-offset: 2px;
	}
	.cell {
		width: 28px;
		height: 31px;
		clip-path: var(--hex);
		background: var(--sw);
	}
	.two {
		display: grid;
		grid-template-columns: repeat(auto-fit, minmax(min(100%, 210px), 1fr));
		gap: 10px;
	}
</style>
