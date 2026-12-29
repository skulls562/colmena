import type es from './es.account';

const account: Record<keyof typeof es, string> = {
	'invite.title': 'Invitations',
	'invite.lead': 'A link so someone can create their own account. It works once and never creates administrators.',
	'invite.new': 'Invite',
	'invite.label': 'Who it is for (optional)',
	'invite.hours': 'How long it lasts',
	'invite.hoursOption': '{n} hours',
	'invite.hoursOptionOne': '1 hour',
	'invite.create': 'Create link',
	'invite.proofTitle': 'Create an invitation',
	'invite.proofLead': 'Anyone with the link will be able to create an account with the role and permissions you chose.',
	'invite.linkTitle': 'Invitation link',
	'invite.linkOnce': 'Copy it now: it cannot be shown again.',
	'invite.linkLocal': 'You came in through “localhost”: this link does not work outside this computer. Open Colmena by its network address and create another.',
	'invite.copy': 'Copy link',
	'invite.copied': 'Link copied.',
	'invite.none': 'No pending invitations.',
	'invite.noLabel': 'Unnamed',
	'invite.expires': 'Expires {date}',
	'invite.revoke': 'Revoke',
	'invite.revoked': 'Invitation revoked.',
	'invite.pageTitle': 'Create your account',
	'invite.pageLead': 'You have been invited to this Colmena. Choose your username and password.',
	'invite.pageAside': 'The invitation works only once.',
	'invite.checking': 'Checking the invitation...',
	'invite.bad': 'This invitation is not valid: it was used, it expired or it was withdrawn. Ask for another one.',
	'invite.signedIn': 'You are already signed in as {name}. Sign out to use the invitation.',
	'invite.logout': 'Sign out',
	'invite.accept': 'Create my account',
	'invite.toLogin': 'Go to sign in'
};

export default account;
