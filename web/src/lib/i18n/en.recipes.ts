// Traducciones al inglés del catálogo de recetas que Go sirve en español (`internal/mc/recipes/data/*.yaml`):
// `name` y `summary` por `Recipe.ID`, `why` por `Recipe.ID` + `Item.ID` y `notes` por `Recipe.ID` + posición.

export type RecipeCatalogField = 'name' | 'summary';

export interface RecipeCatalogText {
	name: string;
	summary: string;
	why: Record<string, string>;
	notes?: string[];
}

export const RECIPE_DEP_WHY_EN = 'Required by another item in this recipe.';

export const RECIPES_EN: Record<string, RecipeCatalogText> = {
	administrar: {
		name: 'Protect an open server',
		summary: 'For servers where strangers can join, with permissions, change logging and anti-cheat.',
		why: {
			Vebnzrzj: 'Moderators get only the commands they need instead of handing out operator.',
			Lu3KuzdV: 'See who caused any griefing and roll it back by area and time.',
			LJNGWSvH: 'Detects the most common movement and combat cheats by simulating the player.',
			gG7VFbG0: 'Player list with visible ranks so everyone knows who moderates.'
		},
		notes: [
			'No anti-cheat is perfect: review its alerts before banning anyone.',
			'Enable “Ask before joining” or the allowlist if you only want people you know.'
		]
	},
	creativo: {
		name: 'Creative and building',
		summary: 'Tools for large-scale building and protected areas so nobody ruins someone else’s work.',
		why: {
			'1u6JkXh5': 'Copy, paste, fill and shape thousands of blocks with a single command.',
			DKY9btbd: 'Regions where only the people you choose can build; uses WorldEdit selections.',
			Vebnzrzj: 'Grants building commands only to the people who should have them.',
			Lu3KuzdV: 'Undoes anything someone breaks, even by hand.',
			evkiwA7V: 'In-game visual editor. Anyone using it needs the Axiom mod in their Minecraft.'
		},
		notes: ['Switch the game mode to Creative in Settings: the recipe does not change server settings.']
	},
	'fabric-comodidad': {
		name: 'Server-side Fabric quality of life',
		summary: 'Everyday improvements that work even when players join with regular Minecraft.',
		why: {
			LVN9ygNV: 'Logs who touched every block and chest, with rollback.',
			Vebnzrzj: 'Group-based permissions; several mods in this list take advantage of it.',
			yn9u3ypm: 'When you die, your items stay in a grave instead of scattering.',
			fALzjamp: 'Pre-generates the map so exploring does not cause stutters.',
			vE2FN5qn: 'Stops mobs from piling up just because they picked up an item.',
			j5niDupl: 'Each player protects their own land using a block.'
		}
	},
	'fabric-rendimiento': {
		name: 'Faster Fabric',
		summary: 'Mods that lighten the server without changing gameplay. Your players do not need to install anything.',
		why: {
			P7dR8mSH: 'The base library required by many mods, including spark; changes nothing on its own.',
			gvQqBUqZ: 'Optimizes physics, mobs and blocks without changing their behavior.',
			uXXizFIs: 'Uses much less memory, especially with many mods.',
			fQEb0iXm: 'Optimizes networking: noticeable with many players online at once.',
			Ps1zyz6x: 'Computes lighting faster while generating chunks and building.',
			r0v8vy1s: 'Much faster redstone with the same result.',
			l6YH9Als: 'Measures real performance; Colmena uses it under Performance.',
			VSNURh3q: 'Generates the world across multiple CPU cores. The most aggressive option: test it on a copy first.'
		}
	},
	minijuegos: {
		name: 'Minigames foundation',
		summary: 'Multiple worlds, regions with their own rules and floating signs; add whichever minigame you want on top.',
		why: {
			'3wmN97b8': 'One world for the lobby and another for each game, with separate rules.',
			DKY9btbd: 'Turns off PvP in the lobby and keeps players from breaking arenas.',
			'1u6JkXh5': 'For building and resetting arenas. Required by WorldGuard.',
			Vebnzrzj: 'Per-world permissions: what applies in one game does not apply in another.',
			lKEzGugV: 'Required by almost all minigame plugins to display scores and names.',
			w02MKsTg: 'Floating text to explain each game and display leaderboards.'
		},
		notes: ['Colmena does not pick the minigame for you: search for it in the store once you have the foundation.']
	},
	'neoforge-rendimiento': {
		name: 'Faster NeoForge',
		summary: 'The most battle-tested performance mods for heavily modded servers.',
		why: {
			gvQqBUqZ: 'Optimizes physics, mobs and blocks without changing their behavior.',
			uXXizFIs: 'Uses much less memory, which matters most with many mods.',
			nmDcB62a: 'Starts up faster and fixes memory leaks. Usually takes a while to release for each new Minecraft version.',
			Wnxd13zP: 'Groups experience orbs together: less lag around farms.',
			l6YH9Als: 'Measures real performance; Colmena uses it under Performance.',
			Ps1zyz6x: 'Computes lighting faster while generating chunks and building.'
		}
	},
	'otras-versiones': {
		name: 'Join with another game version',
		summary: 'Lets players join even if their Minecraft is newer or older than the server.',
		why: {
			P1OZGk5p: 'Translates for players who already updated their Minecraft while your server has not.',
			NpvuJQoq: 'The same in reverse, for players still on an older version.'
		},
		notes: ['Blocks and items that do not exist in the player’s version are shown as similar ones.']
	},
	supervivencia: {
		name: 'Survival with friends',
		summary: 'What almost every survival server ends up adding, without changing how the game plays.',
		why: {
			hXiIvTyT: 'Homes, warps, /tpa, join messages and a basic economy in a single plugin.',
			Vebnzrzj: 'Decides who can use each command, with groups and without making anyone an operator.',
			Lu3KuzdV: 'Records who broke or took what and rolls it back in a moment.',
			O4o4mKaq: 'Each player protects their own land on their own with a golden shovel.',
			fALzjamp: 'Pre-generates the map before players arrive: removes stutters while exploring.',
			'1u6JkXh5': 'For admins to build or fix large areas. Grants a lot of power: only for people you trust.'
		},
		notes: ['GriefPrevention and CoreProtect work from day one; in LuckPerms create your groups with /lp editor.']
	}
};
