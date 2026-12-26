// Traducciones al inglés del asistente de IA y la guía de creación (`internal/mc/assistant/`):
// - `plan.go`: pasos de la guía (`Steps`), notas (`note_codes`), motivos de descarte (`dropped[].code`)
// - `knowledge.go`: motivos de la receta (`items[].why_code`)
// - `proposal.go`: avisos de propuestas (`warning_code`), indisponibilidad (`why_not_code`), descartes (`notice_codes`)
// - `assistant.go`, `parse.go`, `settings.go`: mensajes del sistema (`code`), avisos y motivo de no disponible (`missing_code`)

export type CodedTextFn = string | ((p: Record<string, string>) => string | undefined);

export interface PlanStepText {
	label: string;
	options?: Record<string, { label: string; detail?: string }>;
}

export const PLAN_STEPS_EN: Record<string, PlanStepText> = {
	kind: {
		label: 'How do you want to play?',
		options: {
			plugins: { label: 'With plugins', detail: 'Your friends join with regular Minecraft. The easiest option.' },
			mods: { label: 'With mods', detail: 'New things in the game. With many mods, your friends have to install them too.' },
			modpack: { label: 'A modpack', detail: 'A pre-built, tested pack of mods.' },
			vanilla: { label: 'As it is', detail: 'Standard Minecraft, with nothing added.' },
			'': { label: 'Not sure', detail: 'Colmena will suggest the simplest option.' }
		}
	},
	style: {
		label: 'What will you be doing?',
		options: {
			survival: { label: 'Survival', detail: 'Explore, build and survive together.' },
			creative: { label: 'Building', detail: 'Creative mode, on a big scale.' },
			minigames: { label: 'Minigames', detail: 'Multiple worlds and protected areas.' },
			technical: { label: 'Farms and redstone', detail: 'Machines and automation.' },
			adventure: { label: 'Adventure', detail: 'Villages, dungeons and landscapes.' }
		}
	},
	players: { label: 'How many will play at once?' },
	mc_version: { label: 'Which Minecraft version? (empty: Colmena chooses)' },
	text: { label: 'Describe it in your own words (optional)' }
};

export const PLAN_WHY_EN: Record<string, string> = {
	dependency: 'Required by another item in the list.',
	'recipe.essentialsx': 'Basic commands: /home, /tpa, /spawn, announcements and simple economy.',
	'recipe.luckperms': 'Controls what each player can do without making them an operator.',
	'recipe.coreprotect': 'Logs who places and breaks every block and lets you undo griefing.',
	'recipe.griefprevention': 'Each player claims and protects their own land with a shovel.',
	'recipe.chunky': 'Pre-generates the world so it does not stutter while exploring.',
	'recipe.worldedit_build': 'Build at scale: copy, paste and fill areas.',
	'recipe.worldguard_creative': 'Protects areas so nobody else can touch them.',
	'recipe.multiverse_core': 'Multiple worlds on one server: one per game.',
	'recipe.worldguard_minigames': 'Protects the lobby and sets rules per area.',
	'recipe.worldedit_maps': 'For preparing maps.',
	'recipe.decentholograms': 'Floating text to guide players.',
	'recipe.worldguard_adventure': 'Protects towns and dungeons and sets rules per area.',
	'recipe.bluemap': 'A map of the world in your browser.',
	'recipe.fabric_api': 'The base library required by almost all Fabric mods.',
	'recipe.lithium': 'Makes the server run lighter without changing gameplay.',
	'recipe.ferrite_core': 'Uses less memory.',
	'recipe.carpet': 'Tools for farms and redstone: counters, rules and test players.',
	'recipe.spark': 'Shows what is slowing the server down.',
	'recipe.terralith': 'New landscapes without players having to install anything.'
};

export const PLAN_NOTES_EN: Record<string, CodedTextFn> = {
	'plan.bad_format': 'The model did not reply in the expected format: this plan comes from Colmena’s built-in rules.',
	'plan.no_ai': (p) =>
		p.reason
			? `AI was not used and this plan comes from Colmena’s built-in rules: ${p.reason}.`
			: 'AI was not used and this plan comes from Colmena’s built-in rules.',
	'plan.ram_capped': (p) =>
		p.want && p.room ? `Ideally it would use ${p.want} MB, but this machine can spare ${p.room} MB without choking.` : undefined,
	'plan.mods_client': 'If a mod adds blocks, items or creatures, each player must install it in their game too, with the same version.',
	'plan.plugins_vanilla': (p) =>
		p.mc ? `Your friends can join with regular Minecraft, installing nothing, if they use version ${p.mc}.` : undefined,
	'plan.experimental': (p) => (p.software ? `${p.software} is experimental and may cause more issues.` : undefined),
	'plan.modrinth_offline': (p) =>
		p.reason
			? `Could not reach Modrinth (${p.reason}): the plan has no plugins or mods. You can add them later from the store.`
			: 'Could not reach Modrinth: the plan has no plugins or mods. You can add them later from the store.',
	'plan.older_mc': (p) =>
		p.best && p.latest
			? `Picked Minecraft ${p.best} instead of ${p.latest} because not everything on the list works on the newest release yet.`
			: undefined,
	'plan.modpacks_failed': 'Could not search modpacks right now; there is a search box when creating the server.',
	'plan.modpack_replaces': 'A modpack brings its own server, version and mods: if you pick one, it is installed instead of this plan.'
};

export const PLAN_DROPS_EN: Record<string, CodedTextFn> = {
	'drop.not_found': (p) => (p.software ? `Not found on Modrinth for ${p.software}.` : 'Not found on Modrinth.')
};

export const PROPOSAL_WARNINGS_EN: Record<string, CodedTextFn> = {
	'setting.restart': 'Takes effect when the server restarts.',
	'setting.whitelist': 'Only players on the allowlist will be able to join: add your friends first. Takes effect when the server restarts.',
	'remove.default': 'Its configuration is kept and the removal can be undone. Anything it placed in the world may disappear.',
	'remove.unrequested':
		'You did not name it: make sure it is actually the one failing. Its configuration is kept and the removal can be undone. Anything it placed in the world may disappear.',
	'version.world': 'Make a backup first: the world will be converted and cannot be rolled back.',
	'version.world_and_items': (p) =>
		p.version
			? `Make a backup first: the world will be converted and cannot be rolled back. Afterwards you will need to update your plugins or mods, and some may not support ${p.version} yet.`
			: undefined,
	'doubt.closest': (p) =>
		p.asked ? `This is the closest match to “${p.asked}” on Modrinth: check its page first.` : 'This is the closest match on Modrinth: check its page first.',
	'doubt.few': 'Very few people use it: verify that it is trustworthy.',
	'doubt.closest_and_few': (p) =>
		p.asked
			? `This is the closest match to “${p.asked}” on Modrinth: check its page first. Very few people use it: verify that it is trustworthy.`
			: 'Check its page first. Very few people use it: verify that it is trustworthy.'
};

export const PROPOSAL_WHY_NOT_EN: Record<string, string> = {
	'phase.running': 'The server is running: stop it first.',
	'proposal.expired': 'It is more than a day old and the server may have changed: ask again.'
};

export const ASSISTANT_MISSING_EN: Record<string, string> = {
	'missing.disabled': 'The assistant is turned off; an administrator can enable it in Settings.',
	'missing.model': 'Pick a model in the assistant settings.',
	'missing.anthropic_key': 'Missing Anthropic API key in the assistant settings.'
};

export const ASSISTANT_MISSING_FALLBACK_EN: Record<string, string> = {
	'El asistente está apagado; un administrador puede encenderlo en Ajustes.': ASSISTANT_MISSING_EN['missing.disabled'],
	'Falta elegir el modelo en los ajustes del asistente.': ASSISTANT_MISSING_EN['missing.model'],
	'Falta la clave de Anthropic en los ajustes del asistente.': ASSISTANT_MISSING_EN['missing.anthropic_key'],
	'La clave guardada no se puede leer; vuelve a ponerla en los ajustes del asistente.':
		'The saved API key cannot be read; enter it again in the assistant settings.'
};

export const ASSISTANT_MESSAGES_EN: Record<string, CodedTextFn> = {
	'reply.empty': 'The model did not return anything useful. Try asking another way.',
	'system.done': (p) => (p.command ? `Done: ${p.command}.` : 'Done.')
};

export const ASSISTANT_NOTICES_EN: Record<string, CodedTextFn> = {
	'notice.cut': 'The reply was cut off because it hit the token limit.',
	'notice.format': 'The model did not reply in the expected format: showing its text only, without proposals.',
	'notice.proposal': 'Discarded a proposal from the model that did not have a valid format.',
	'notice.links': 'Removed links to sites Colmena does not recognize.',
	'notice.stranger': (p) =>
		p.who
			? `The reply talks about granting or revoking permissions for “${p.who}”, whom you did not mention. Do not do it unless you know who they are: someone may be trying to trick the assistant.`
			: undefined,
	'reject.too_many': 'The model proposed too many things at once: only the first ones are shown.',
	'reject.unknown_type': (p) => (p.type ? `The model proposed something the assistant cannot do (“${p.type}”) and it was discarded.` : undefined),
	'reject.unknown_action': (p) => (p.action ? `The model proposed an action that does not exist (“${p.action}”) and it was discarded.` : undefined),
	'reject.eula': 'The model proposed accepting terms on your behalf and it was discarded: only you can decide that.',
	'reject.bad_player': (p) => (p.title ? `The model proposed “${p.title}” on something that is not a player name and it was discarded.` : undefined),
	'reject.unasked_player': (p) =>
		p.title && p.player
			? `The model proposed “${p.title}” for “${p.player}” and it was discarded: you did not ask for it. If you want it, ask directly or do it from Players. If you do not know why this showed up, someone may have written in the console to trick it.`
			: undefined,
	'reject.whitelist_off': 'The model proposed turning off the allowlist and it was discarded: that lets anyone join. If you want that, do it from Players.',
	'reject.unasked_action': (p) =>
		p.title ? `The model proposed “${p.title}” and it was discarded: you did not ask for it. If you want it, ask directly.` : undefined,
	'reject.say_link': 'The model proposed an announcement containing a link or address and it was discarded.',
	'reject.ram_too_high': 'The model proposed more memory than fits on this machine and it was discarded.',
	'reject.bad_params': (p) => (p.title ? `The model proposed “${p.title}” with invalid values and it was discarded.` : undefined),
	'reject.unsettable': (p) => (p.key ? `The model proposed changing a setting it is not allowed to touch (“${p.key}”) and it was discarded.` : undefined),
	'reject.protection': (p) => (p.label ? `The model proposed removing a protection (“${p.label}”) and it was discarded.` : undefined),
	'reject.motd_link': 'The model proposed a welcome message with a link or formatting codes and it was discarded.',
	'reject.unasked_setting': (p) =>
		p.label ? `The model proposed changing “${p.label}” and it was discarded: you did not ask for it. If you want it, ask directly.` : undefined,
	'reject.bad_setting_chars': (p) =>
		p.label ? `The model proposed a value that is too long or has unusual characters for “${p.label}” and it was discarded.` : undefined,
	'reject.no_props': 'The model proposed changing a setting, but the server settings cannot be read right now.',
	'reject.bad_setting_value': (p) => (p.label ? `The model proposed an invalid value for “${p.label}” and it was discarded.` : undefined),
	'reject.no_content': 'The model proposed installing something, but this server does not support plugins or mods.',
	'reject.search_failed': (p) => (p.name && p.error ? `Could not search “${p.name}” on Modrinth: ${p.error}.` : undefined),
	'reject.install_not_found': (p) =>
		p.name ? `The model proposed installing “${p.name}”, which was not found on Modrinth for your server.` : undefined,
	'reject.forecast_failed': (p) => (p.name && p.error ? `Could not check “${p.name}” on Modrinth: ${p.error}.` : undefined),
	'reject.untrusted_install': (p) =>
		p.name
			? `The model proposed installing “${p.name}”, which very few people use and you did not name, so it was discarded. If you want it, look it up in the store.`
			: undefined,
	'reject.install_impossible': (p) =>
		p.name && p.reason ? `The model proposed installing “${p.name}”, but it cannot be installed: ${p.reason}.` : undefined,
	'reject.remove_not_found': (p) =>
		p.name ? `The model proposed removing “${p.name}”, which is not recognized among installed items.` : undefined,
	'reject.remove_guard': (p) =>
		p.name ? `The model proposed removing “${p.name}”, which looks like it protects your server, and it was discarded: you did not name it.` : undefined,
	'reject.bad_version': 'The model proposed an invalid Minecraft version and it was discarded.',
	'reject.unasked_version': (p) =>
		p.version
			? `The model proposed switching to Minecraft ${p.version} and it was discarded: it cannot be undone and you did not ask for it. If you want it, ask directly.`
			: undefined,
	'reject.downgrade': (p) =>
		p.version
			? `The model proposed switching to Minecraft ${p.version}, which is not newer than yours, and it was discarded: downgrading corrupts the world.`
			: undefined,
	'reject.versions_failed': (p) => (p.error ? `Could not check which Minecraft versions are available: ${p.error}.` : undefined),
	'reject.version_unstable': (p) =>
		p.version ? `The model proposed Minecraft ${p.version}, which has no stable release for your server, and it was discarded.` : undefined
};

/** Traduce avisos de `doctor.Explanation.notices` (que llegan sin `notice_codes`). */
export function translateExplainNoticeEn(text: string): string {
	const exact: Record<string, string> = {
		'La respuesta se cortó porque llegó al límite de tokens.': ASSISTANT_NOTICES_EN['notice.cut'] as string,
		'El modelo no contestó con el formato acordado: se enseña su texto, sin propuestas.': ASSISTANT_NOTICES_EN['notice.format'] as string,
		'Se descartó una propuesta del modelo que no tenía una forma válida.': ASSISTANT_NOTICES_EN['notice.proposal'] as string,
		'Se quitaron enlaces a sitios que Colmena no conoce.': ASSISTANT_NOTICES_EN['notice.links'] as string
	};
	if (exact[text]) return exact[text];
	const discarded = /^También proponía «(.+)» y se descartó: nadie lo ha pedido\.$/.exec(text);
	if (discarded) return `It also proposed “${discarded[1]}” and it was discarded: nobody asked for it.`;
	const chat = /^También propone «(.+)»: pregúntale en el chat para aplicarlo desde ahí\.$/.exec(text);
	if (chat) return `It also proposes “${chat[1]}”: ask in the chat to apply it from there.`;
	const stranger = /^La respuesta habla de dar o quitar permisos a «(.+)», a quien tú no has nombrado\./.exec(text);
	if (stranger) return (ASSISTANT_NOTICES_EN['notice.stranger'] as (p: Record<string, string>) => string)({ who: stranger[1] });
	return text;
}
