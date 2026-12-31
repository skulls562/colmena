import { defineConfig } from '@playwright/test';

// Recorridos contra el programa de Go de verdad (tests/e2e/colmena.ts lo arranca en una carpeta temporal y solo en
// 127.0.0.1). Antes: npm run build y go build -o dist/colmena-e2e[.exe] ./cmd/colmena desde la raíz.
export default defineConfig({
	testDir: 'tests/e2e',
	globalSetup: './tests/e2e/colmena.ts',
	// Un solo Colmena con estado: en orden y de uno en uno.
	workers: 1,
	forbidOnly: !!process.env.CI,
	timeout: 60_000,
	reporter: process.env.CI ? [['list'], ['github']] : 'list',
	outputDir: 'test-results',
	use: { baseURL: process.env.COLMENA_E2E_URL, locale: 'es-ES', trace: 'retain-on-failure' }
});
