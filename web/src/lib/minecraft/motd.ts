/** Los códigos «§» del mensaje de bienvenida, para la vista previa. */
export const MOTD_COLORS: Record<string, string> = {
	'0': '#000000', '1': '#0000aa', '2': '#00aa00', '3': '#00aaaa', '4': '#aa0000', '5': '#aa00aa', '6': '#ffaa00', '7': '#aaaaaa',
	'8': '#555555', '9': '#5555ff', a: '#55ff55', b: '#55ffff', c: '#ff5555', d: '#ff55ff', e: '#ffff55', f: '#ffffff'
};

export interface MotdPart {
	text: string;
	color?: string;
	bold?: boolean;
	italic?: boolean;
	underline?: boolean;
	strike?: boolean;
}

/** Parte el mensaje en líneas de trozos con estilo. Un color borra los estilos anteriores, como en el juego. */
export function parseMotd(motd: string): MotdPart[][] {
	return motd.split('\n').slice(0, 2).map((line) => {
		const out: MotdPart[] = [];
		let style: Omit<MotdPart, 'text'> = {};
		let text = '';
		const flush = () => {
			if (text) out.push({ ...style, text });
			text = '';
		};
		for (let i = 0; i < line.length; i++) {
			if (line[i] !== '§') {
				text += line[i];
				continue;
			}
			const c = (line[++i] ?? '').toLowerCase();
			flush();
			if (MOTD_COLORS[c]) style = { color: MOTD_COLORS[c] };
			else if (c === 'l') style = { ...style, bold: true };
			else if (c === 'o') style = { ...style, italic: true };
			else if (c === 'n') style = { ...style, underline: true };
			else if (c === 'm') style = { ...style, strike: true };
			else if (c === 'r') style = {};
		}
		flush();
		return out;
	});
}
