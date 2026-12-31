import adapter from '@sveltejs/adapter-static';
import { sveltekit } from '@sveltejs/kit/vite';
import { defineConfig } from 'vitest/config';

// En desarrollo, /api y el WebSocket van al backend de Go. Sin changeOrigin: la API exige que Origin coincida (docs/API.md).
const backend = process.env.COLMENA_BACKEND ?? 'http://127.0.0.1:8420';

export default defineConfig({
	plugins: [
		sveltekit({
			// class: y {@const} siguen soportados; el aviso de deprecación solo añade ruido.
			compilerOptions: { warningFilter: (w) => !['class_directive_deprecated', 'const_tag_deprecated'].includes(w.code) },
			serviceWorker: { register: false }, // lo registra src/lib/pwa/register.ts (solo en contexto seguro y sin DNT)
			// SPA: todo cae en index.html y el router del cliente decide.
			adapter: adapter({ pages: 'build', assets: 'build', fallback: 'index.html', precompress: false, strict: false })
		})
	],
	server: { proxy: { '/api': { target: backend, ws: true } } },
	test: { include: ['tests/**/*.test.ts'], exclude: ['tests/e2e/**'], environment: 'node' }
});
