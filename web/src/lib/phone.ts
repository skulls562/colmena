// Lógica de la guía «Úsalo en el celular»: qué dirección escribir en el teléfono.

/** IPv4 de una red de casa. Las de Tailscale (100.64/10) no sirven para entrar solo por la wifi. */
export function isHomeIPv4(host: string): boolean {
	const parts = host.split('.');
	if (parts.length !== 4 || parts.some((p) => !/^\d{1,3}$/.test(p) || Number(p) > 255)) return false;
	const [a, b] = parts.map(Number) as [number, number];
	return a === 10 || (a === 192 && b === 168) || (a === 172 && b >= 16 && b <= 31);
}

/**
 * La IP de este equipo en la red de casa: la de la barra de direcciones si ya se entró por ella; si no, la que
 * un servidor de Minecraft da como dirección de casa («192.168.1.20:25565»). Vacía si no se sabe.
 */
export function detectedIp(hostname: string, gameAddress = ''): string {
	if (isHomeIPv4(hostname)) return hostname;
	const host = gameAddress.replace(/:\d+$/, '');
	return isHomeIPv4(host) ? host : '';
}

export const panelUrl = (ip: string, protocol: string, port: string): string => `${protocol}//${ip}${port ? `:${port}` : ''}`;

/** Se entra por un nombre con HTTPS (Tailscale o un proxy): esa misma dirección es la del celular. */
export function isNamedSite(protocol: string, hostname: string): boolean {
	return protocol === 'https:' && hostname !== 'localhost' && !hostname.startsWith('[') && !/^[\d.]+$/.test(hostname);
}
