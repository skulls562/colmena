<script lang="ts">
	import { api } from '#lib/api.ts';
	import Avatar from './Avatar.svelte';
	import { t } from '#lib/i18n/index.ts';
	import { LOCALE_STORAGE_KEY, LOCALES } from '#lib/i18n/index.ts';
	import { sendImage } from '#lib/images.svelte.ts';
	import { errorMessage, instances, session, toast } from '#lib/stores.svelte.ts';
	import type { Accent, Profile } from '#lib/types.ts';

	const ACCENTS = ['cesped', 'agua', 'lava', 'amatista'] as const;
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

<div class="form">
	<div class="photo">
		<Avatar at={profile?.avatar} size={64} />
		<label class="btn">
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
		{#if profile?.avatar}<button type="button" class="btn ghost" disabled={busy} onclick={() => photo(null)}>{t('profile.photoRemove')}</button>{/if}
	</div>

	<form
		class="name"
		onsubmit={(e) => {
			e.preventDefault();
			save({ display_name: name });
		}}
	>
		<div class="field">
			<label for="pf-name">{t('profile.name')}</label>
			<input id="pf-name" class="input" bind:value={name} maxlength="40" autocomplete="nickname" aria-describedby="pf-name-h" />
			<p id="pf-name-h" class="hint">{t('profile.nameHelp')}</p>
		</div>
		<button class="btn" disabled={busy}>{t('common.save')}</button>
	</form>

	<div class="field">
		<label for="pf-accent">{t('profile.accent')}</label>
		<select id="pf-accent" class="input" value={profile?.accent || 'cesped'} onchange={(e) => save({ accent: e.currentTarget.value as Accent })}>
			{#each ACCENTS as a (a)}<option value={a}>{t(`profile.accent.${a}`)}</option>{/each}
		</select>
	</div>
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

<style>
	.form {
		display: grid;
		gap: 14px;
		max-width: 460px;
	}
	.photo,
	.name {
		display: flex;
		align-items: center;
		gap: 10px;
		flex-wrap: wrap;
	}
	.name .field {
		flex: 1;
		min-width: 200px;
	}
	label.btn:focus-within {
		outline: 2px solid var(--accent);
		outline-offset: 2px;
	}
</style>
