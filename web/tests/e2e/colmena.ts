import { spawn } from 'node:child_process';
import { once } from 'node:events';
import { existsSync } from 'node:fs';
import { mkdtemp, rm } from 'node:fs/promises';
import { tmpdir } from 'node:os';
import { join, resolve } from 'node:path';

/** Arranca Colmena con una carpeta de datos nueva y devuelve cómo apagarlo y borrarla. */
export default async function start() {
	const bin = resolve(process.env.COLMENA_BIN ?? `../dist/colmena-e2e${process.platform === 'win32' ? '.exe' : ''}`);
	if (!existsSync(bin)) throw new Error(`Falta ${bin}: npm run build y go build -o dist/colmena-e2e ./cmd/colmena`);
	const data = await mkdtemp(join(tmpdir(), 'colmena-e2e-'));
	// Puerto 0: uno libre, para no chocar con un Colmena instalado. COLMENA_DEV enseña el servidor de prueba.
	const child = spawn(bin, ['serve', '--data', data, '--listen', '127.0.0.1:0'], { env: { ...process.env, COLMENA_DEV: '1' }, stdio: ['ignore', 'pipe', 'pipe'] });

	const stop = async () => {
		if (child.exitCode === null && child.signalCode === null) {
			const gone = once(child, 'exit');
			child.kill('SIGTERM');
			await gone;
		}
		await rm(data, { recursive: true, force: true, maxRetries: 10, retryDelay: 300 });
	};

	let log = '';
	const url = await new Promise<string>((done, fail) => {
		const timer = setTimeout(() => fail(new Error(`Colmena no arrancó a tiempo:\n${log}`)), 30_000);
		child.stderr.on('data', (d) => (log += d));
		child.stdout.on('data', (d) => {
			log += d;
			const m = /está lista en (http:\/\/127\.0\.0\.1:\d+)/.exec(log);
			if (m) {
				clearTimeout(timer);
				done(m[1]!);
			}
		});
		child.on('exit', (code) => fail(new Error(`Colmena salió con ${code}:\n${log}`)));
	}).catch(async (e) => {
		await stop();
		throw e;
	});
	process.env.COLMENA_E2E_URL = url;
	return stop;
}
