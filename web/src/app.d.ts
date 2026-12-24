/// <reference types="vite/client" />
declare global {
	namespace App {}
	interface ImportMetaEnv {
		readonly VITE_MOCK?: string;
	}
}
export {};
