import type es from './es.account';

const account: Record<keyof typeof es, string> = {
	'invite.copy': 'Copy link',
	'invite.copied': 'Link copied.',
	'profile.title': 'Profile',
	'profile.name': 'Display name (optional)',
	'profile.nameHelp': 'Decoration only: your username is what signs you in and shows in the audit log.',
	'profile.photo': 'Picture',
	'profile.photoUp': 'Upload picture',
	'profile.photoRemove': 'Remove picture',
	'profile.photoSaved': 'Picture saved.',
	'profile.accent': 'Accent color',
	'profile.accent.miel': 'Honey',
	'profile.accent.cesped': 'Grass',
	'profile.accent.agua': 'Water',
	'profile.accent.lava': 'Magma',
	'profile.accent.amatista': 'Amethyst',
	'profile.langAuto': 'This browser’s',
	'profile.home': 'When signing in, open',
	'profile.saved': 'Profile saved.'
};

export default account;
