import type es from './es';
import actions from './en.actions';
import account from './en.account';
import hive from './en.hive';
import cloud from './en.cloud';
import transfer from './en.transfer';
import sync from './en.sync';
import loan from './en.loan';
import google from './en.google';
import signin from './en.signin';
import extra from './en.extra';
import partA from './en.partA';
import partB from './en.partB';
import mcC from './en.mcC';
import mcD from './en.mcD';
import mcE from './en.mcE';
import misc from './en.misc';
import power from './en.power';
import phone from './en.phone';
import sections from './en.sections';
import pwa from './en.pwa';
import seal from './en.seal';
import packs from './en.packs';
import guard from './en.guard';
import discord from './en.discord';
import sets from './en.sets';

// Inglés completo: mismas claves y marcadores {x} que es.ts (lo comprueba tests/i18n-en.test.ts).
// Se reparte en fragmentos para que ningún archivo pase de ~400 líneas.
const en: Partial<Record<keyof typeof es, string>> = {
	...partA,
	...partB,
	...mcC,
	...mcD,
	...mcE,
	...phone,
	...sections,
	...pwa,
	...seal,
	...packs,
	...guard,
	...actions,
	...discord,
	...misc,
	...power,
	...extra,
	...account,
	...hive,
	...cloud,
	...transfer,
	...sync,
	...loan,
	...google,
	...signin,
	...sets
};
export default en;
