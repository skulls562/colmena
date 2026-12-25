// Permission to install and change files (per-operator checkbox). Merged into en.ts.
const guard = {
	'perm.needModify': 'Your account is not allowed to install or change files. An administrator can allow it in Users.',
	'admin.modify': 'Install content and change files',
	'admin.modifyOf': 'Allow {name} to install content and change files',
	'admin.modifyHelp': 'Plugins, mods, datapacks and files are programs that run on this computer: only give it to someone you would trust with the whole computer. It only applies to the operator role.',
	'admin.modifyAlways': 'Can install and change files',
	'admin.modifyGiveTitle': 'Let {name} install and change files',
	'admin.modifyGiveLead': '{name} will be able to upload plugins, mods and files, and run programs on this computer with them: in practice this equals an administrator. Confirm with your password.',
	'admin.modifyTakeTitle': 'Stop {name} from changing files',
	'admin.modifyTakeLead': '{name} will still start, stop and use the console, players and backups, but will not install or change files. What they already installed stays. Confirm with your password.',
	'admin.modifyGiven': '{name} can now install and change files.',
	'admin.modifyTaken': '{name} can no longer install or change files.',
	'admin.modifyInherited': 'These operators come from an earlier version and keep the permission to install and change files: {names}. Decide whether they keep it.',
	'admin.modifyReview': 'Not reviewed',
	'admin.modifyKeep': 'Keep',
	'lib.modifyInherited': 'Some operators keep the permission to install and change files from an earlier version: {names}.',
	'lib.modifyInheritedLink': 'Review it in Users'
} as const;

export default guard;
