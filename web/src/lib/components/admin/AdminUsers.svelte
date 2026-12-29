<script lang="ts">
	import { validName } from '#lib/username.ts';
	import { api } from '#lib/api.ts';
	import AreaPicker from './AreaPicker.svelte';
	import Avatar from '../Avatar.svelte';
	import ConfirmDialog from '../ConfirmDialog.svelte';
	import EmptyState from '../EmptyState.svelte';
	import FormDialog from '../FormDialog.svelte';
	import Menu, { type MenuItem } from '../Menu.svelte';
	import ProofAsk, { type ProofPending } from '../ProofAsk.svelte';
	import { formatDateTime } from '#lib/format.ts';
	import { t } from '#lib/i18n/index.ts';
	import { areaChoice, areaPermissions, ROLE_KEY, type AreaChoice } from '#lib/perms.ts';
	import { errorMessage, instances, refreshInstances, session, toast } from '#lib/stores.svelte.ts';
	import type { AdminProof, Role, User } from '#lib/types.ts';

	let list = $state<User[] | null>(null);
	let error = $state<string | null>(null);
	let create = $state(false);
	let pwFor = $state<User | null>(null);
	let pwOpen = $state(false);
	let delFor = $state<User | null>(null);
	let delOpen = $state(false);
	let areasFor = $state<User | null>(null);
	let areasOpen = $state(false);
	let areas = $state<AreaChoice>(areaChoice(undefined, []));
	const serverIds = () => instances.list.map((i) => i.id);
	/** Cada diálogo empieza de cero: una cuenta nueva alcanza todo. */
	function newUser() {
		areas = areaChoice(undefined, serverIds());
		create = true;
	}
	async function editAreas(u: User) {
		if (!instances.loaded) await refreshInstances();
		areas = areaChoice(u.permissions, serverIds());
		areasFor = u;
		areasOpen = true;
	}

	let proof: ReturnType<typeof ProofAsk>;
	const askProof = (p: ProofPending) => proof.ask(p);

	const ROLES: Role[] = ['viewer', 'operator', 'admin'];
	const roleOptions = ROLES.map((r) => ({ value: r, label: t(ROLE_KEY[r]) }));
	const inherited = $derived((list ?? []).filter((u) => u.can_modify_inherited));
	const admins = $derived((list ?? []).filter((u) => u.role === 'admin').length);

	async function load() {
		error = null;
		try {
			list = await api.listUsers();
		} catch (e) {
			error = errorMessage(e);
		}
	}
	$effect(() => {
		load();
		refreshInstances();
	});

	function setRole(u: User, role: Role, select: HTMLSelectElement) {
		if (role === u.role) return;
		askProof({
			title: t('admin.roleConfirmTitle', { name: u.username }),
			lead: t(role === 'operator' ? 'admin.roleOperatorLead' : 'admin.roleConfirmLead', { name: u.username, role: t(ROLE_KEY[role]) }),
			run: async (proof) => {
				const n = await api.patchUser(u.id, { role, ...proof });
				list = (list ?? []).map((x) => (x.id === n.id ? n : x));
				toast(t('admin.roleSet', { name: u.username, role: t(ROLE_KEY[role]) }));
				await load();
			},
			cancel: () => (select.value = u.role)
		});
	}
	/** Darlo es dejarle ejecutar programas en este equipo; confirmar uno heredado usa el mismo camino. */
	function setModify(u: User, on: boolean, box?: HTMLInputElement) {
		askProof({
			title: t(on ? 'admin.modifyGiveTitle' : 'admin.modifyTakeTitle', { name: u.username }),
			lead: t(on ? 'admin.modifyGiveLead' : 'admin.modifyTakeLead', { name: u.username }),
			run: async (proof) => {
				await api.patchUser(u.id, { can_modify: on, ...proof });
				toast(t(on ? 'admin.modifyGiven' : 'admin.modifyTaken', { name: u.username }));
				await load();
				session.user = await api.me(); // el aviso de la portada sale de aquí
			},
			cancel: () => {
				if (box) box.checked = u.can_modify;
			}
		});
	}
	function menu(u: User): MenuItem[] {
		const last = u.role === 'admin' && admins <= 1;
		const me = u.id === session.user?.id;
		return [
			{ key: 'areas', label: t('admin.areas'), disabled: u.role === 'admin', reason: t('admin.modifyAlways') },
			{ key: 'pw', label: t('admin.setPassword'), disabled: me, reason: t('admin.ownPassword') },
			{ key: 'reset', label: t('admin.resetTotp'), disabled: !u.totp.enabled, reason: t('admin.noTotp') },
			{ key: 'del', label: t('admin.delete'), danger: true, separator: true, disabled: last || me, reason: me ? t('admin.cantSelf') : t('admin.lastAdmin') }
		];
	}
	function pick(u: User, k: string) {
		if (k === 'areas') editAreas(u);
		else if (k === 'pw') ((pwFor = u), (pwOpen = true));
		else if (k === 'reset')
			askProof({
				title: t('admin.resetTitle'),
				lead: t('admin.resetBody', { name: u.username }),
				label: t('admin.resetTotp'),
				danger: true,
				run: async (proof) => {
					await api.resetUserTotp(u.id, proof);
					toast(t('admin.resetDone'));
					await load();
				}
			});
		else if (k === 'del') ((delFor = u), (delOpen = true));
	}
</script>

<div class="head">
	<div class="leads">
		<p class="muted lead">{t('admin.usersLead')}</p>
		<p class="note warn" role="note" data-operator-note>{t('admin.operatorEq')}</p>
	</div>
	<button class="btn primary" onclick={newUser}>{t('admin.newUser')}</button>
</div>

{#if error}
	<EmptyState tone="error" title={t('admin.errorTitle')} body={error}><button class="btn" onclick={load}>{t('common.retry')}</button></EmptyState>
{:else if !list}
	<div class="skeleton" style="height:200px" aria-busy="true"></div>
{:else}
	{#if inherited.length}<p class="note warn" role="status" data-inherited-note>{t('admin.modifyInherited', { names: inherited.map((u) => u.username).join(', ') })}</p>{/if}
	<div class="card">
		<table class="tbl">
			<caption class="sr-only">{t('admin.users')}</caption>
			<thead><tr><th>{t('auth.username')}</th><th>{t('admin.role')}</th><th class="tw">{t('acct.totp')}</th><th class="since">{t('admin.created')}</th><th><span class="sr-only">{t('files.actions')}</span></th></tr></thead>
			<tbody>
				{#each list as u (u.id)}
					<tr>
						<td class="mono">{#if u.profile?.avatar}<Avatar at={u.profile.avatar} userId={u.id} size={24} />&nbsp;{/if}{u.username}{#if u.profile?.display_name}<span class="muted dn">{u.profile.display_name}</span>{/if}{#if u.id === session.user?.id}<span class="muted">&nbsp;·&nbsp;{t('admin.you')}</span>{/if}</td>
						<td>
							<label class="sr-only" for="role-{u.id}">{t('admin.roleOf', { name: u.username })}</label>
							<select id="role-{u.id}" class="input role" value={u.role} disabled={u.role === 'admin' && admins <= 1} title={u.role === 'admin' && admins <= 1 ? t('admin.lastAdmin') : ''} onchange={(e) => setRole(u, e.currentTarget.value as Role, e.currentTarget)}>
								{#each roleOptions as o (o.value)}<option value={o.value}>{o.label}</option>{/each}
							</select>
							{#if u.role === 'operator'}
								<label class="check modify"><input type="checkbox" checked={u.can_modify} aria-label={t('admin.modifyOf', { name: u.username })} onchange={(e) => setModify(u, e.currentTarget.checked, e.currentTarget)} />{t('admin.modify')}</label>
								{#if u.can_modify_inherited}<span class="review">{t('admin.modifyReview')} <button class="btn sm ghost" onclick={() => setModify(u, true)}>{t('admin.modifyKeep')}</button></span>{/if}
							{:else if u.role === 'admin'}
								<span class="muted always">{t('admin.modifyAlways')}</span>
							{/if}
						</td>
						<td class="tw">
							{#if u.totp.enabled}<span>{t('admin.totpOn')}</span> <span class="muted">· {t('acct.codesLeft', { n: u.totp.recovery_codes_left })}</span>
							{:else if u.totp.required}<span class="bad">{t('admin.totpMissing')}</span>
							{:else}<span class="muted">{t('admin.totpOff')}</span>{/if}
						</td>
						<td class="since muted">{formatDateTime(u.created_at)}</td>
						<td class="act"><Menu items={menu(u)} label={t('files.actionsFor', { name: u.username })} onpick={(k) => pick(u, k)} /></td>
					</tr>
				{/each}
			</tbody>
		</table>
	</div>
{/if}

<FormDialog
	bind:open={create}
	title={t('admin.newUser')}
	lead={t('admin.newUserLead')}
	fields={[
		{ key: 'username', label: t('auth.userOrEmail'), mono: true, autocomplete: 'off' },
		{ key: 'password', label: t('admin.tempPassword'), type: 'password', autocomplete: 'new-password', hint: t('auth.pwHelp', { n: 10 }) },
		{ key: 'role', label: t('admin.role'), type: 'select', value: 'viewer', options: roleOptions, hint: t('admin.roleHelp') },
		{ key: 'can_modify', label: t('admin.modify'), type: 'checkbox', value: false, hint: t('admin.modifyHelp') }
	]}
	submitLabel={t('admin.createUser')}
	validate={(v) => ({
		...(validName(String(v.username)) ? {} : { username: t('auth.userInvalid') }),
		...(String(v.password).length < 10 || String(v.password).length > 128 ? { password: t('auth.pwShort', { n: 10 }) } : {})
	})}
	onsubmit={async (v) => {
		const body = {
			username: String(v.username).trim().toLowerCase(),
			password: String(v.password),
			role: v.role as Role,
			...(v.role === 'operator' && v.can_modify ? { can_modify: true } : {}),
			...(v.role === 'admin' ? {} : { permissions: areaPermissions($state.snapshot(areas)) })
		};
		const created = async (admin?: AdminProof) => {
			await api.createUser({ ...body, ...admin });
			toast(t('admin.created2', { name: body.username }));
			await load();
		};
		// Un administrador o un operador nuevo ejecuta programas en este equipo, y elegir áreas también: siempre piden la prueba.
		await askProof({
			title: t(body.role === 'admin' ? 'admin.createAdminTitle' : body.role === 'operator' ? 'admin.createOperatorTitle' : 'admin.createViewerTitle'),
			lead: t(body.role === 'admin' ? 'admin.createAdminLead' : body.role === 'viewer' ? 'admin.createViewerLead' : body.can_modify ? 'admin.modifyGiveLead' : 'admin.createOperatorLead', { name: body.username }),
			label: t('admin.createUser'),
			run: created
		});
	}}
>
	{#snippet children(v)}
		{#if v.role !== 'admin'}<AreaPicker bind:value={areas} />{/if}
	{/snippet}
</FormDialog>
<FormDialog
	bind:open={areasOpen}
	title={t('admin.areasTitle', { name: areasFor?.username ?? '' })}
	fields={[]}
	submitLabel={t('common.save')}
	onsubmit={async () => {
		const target = areasFor;
		if (!target) return;
		const permissions = areaPermissions($state.snapshot(areas));
		await askProof({
			title: t('admin.areasTitle', { name: target.username }),
			lead: t('admin.areasProofLead', { name: target.username }),
			label: t('common.save'),
			run: async (proof) => {
				await api.patchUser(target.id, { permissions, ...proof });
				toast(t('admin.areasSet', { name: target.username }));
				await load();
			}
		});
	}}
>
	{#snippet children()}<AreaPicker bind:value={areas} />{/snippet}
</FormDialog>
<FormDialog
	bind:open={pwOpen}
	title={t('admin.setPassword')}
	lead={t('admin.setPasswordLead', { name: pwFor?.username ?? '' })}
	fields={[{ key: 'password', label: t('acct.pwNew'), type: 'password', autocomplete: 'new-password', hint: t('auth.pwHelp', { n: 10 }) }]}
	submitLabel={t('admin.setPassword')}
	validate={(v) => (String(v.password).length < 10 || String(v.password).length > 128 ? { password: t('auth.pwShort', { n: 10 }) } : {})}
	onsubmit={async (v) => {
		const target = pwFor;
		if (!target) return;
		const password = String(v.password);
		await askProof({
			title: t('admin.pwConfirmTitle', { name: target.username }),
			lead: t('admin.pwConfirmLead', { name: target.username }),
			label: t('admin.setPassword'),
			run: async (proof) => {
				await api.patchUser(target.id, { password, ...proof });
				toast(t('admin.pwSet'));
			}
		});
	}}
/>
<ProofAsk bind:this={proof} />
<ConfirmDialog
	bind:open={delOpen}
	title={t('admin.deleteTitle', { name: delFor?.username ?? '' })}
	body={t('admin.deleteBody')}
	requireText={delFor?.username ?? ''}
	confirmLabel={t('admin.delete')}
	onconfirm={async () => {
		const target = delFor;
		if (!target) return;
		// Borrar una cuenta pide la contraseña de quien actúa (y su código, si lo usa).
		await askProof({
			title: t('admin.deleteProofTitle', { name: target.username }),
			lead: t('admin.deleteProofLead'),
			label: t('admin.delete'),
			danger: true,
			run: async (admin) => {
				await api.deleteUser(target.id, admin);
				toast(t('admin.deleted', { name: target.username }));
				await load();
			}
		});
	}}
/>

<style>
	[data-inherited-note] {
		margin-bottom: 14px;
	}
	.head {
		display: flex;
		justify-content: space-between;
		align-items: flex-start;
		gap: 12px;
		flex-wrap: wrap;
		margin-bottom: 14px;
	}
	.leads {
		display: grid;
		gap: 8px;
		max-width: 60ch;
	}
	.lead {
		font-size: 14px;
	}
	.dn {
		display: block;
		font-family: var(--font);
		font-size: 13px;
	}
	.role {
		min-height: 36px;
		width: auto;
		min-width: 130px;
	}
	.modify {
		font-size: 14px;
		margin-top: 6px;
	}
	.review,
	.always {
		display: block;
		font-size: 13px;
		margin-top: 4px;
	}
	.review {
		color: var(--warn-text);
	}
	.bad {
		color: var(--bad-text);
	}
	.act {
		width: 52px;
		text-align: right;
	}
	@media (max-width: 720px) {
		.since,
		.tw {
			display: none;
		}
	}
</style>
