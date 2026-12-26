// Traducciones al inglés de la guía «Ayúdame a armarlo» (`internal/mc/planner/`): pasos (`Steps`), notas (`note_codes`), motivos de
// descarte (`dropped[].code`) y motivos de la receta (`items[].why_code`).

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
	mc_version: { label: 'Which Minecraft version? (empty: Colmena chooses)' }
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
			: undefined
};

export const PLAN_DROPS_EN: Record<string, CodedTextFn> = {
	'drop.not_found': (p) => (p.software ? `Not found on Modrinth for ${p.software}.` : 'Not found on Modrinth.')
};
