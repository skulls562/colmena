// Enlaces del autor y sus iconos en pixel art (cada «#» es un píxel de una rejilla de 12 × 12).

export interface AuthorLink {
	name: string;
	/** Vacía: todavía no hay y no se muestra. */
	url: string;
	pixels: readonly string[];
}

const LINKS: readonly AuthorLink[] = [
	{
		name: 'GitHub',
		url: 'https://github.com/skulls562',
		pixels: ['...######...', '.##########.', '.##.####.##.', '###......###', '##........##', '##........##', '##........##', '###......###', '####....####', '##.##..#####', '.##....####.', '...#....#...']
	},
	{
		name: 'Discord',
		url: '',
		pixels: ['............', '............', '..##....##..', '.##########.', '.##########.', '############', '###..##..###', '###..##..###', '############', '############', '.###....###.', '............']
	},
	{
		name: 'X',
		url: '',
		pixels: ['............', '.###.....#..', '..###...#...', '...##..#....', '....###.....', '.....###....', '....####....', '....#.###...', '...#..###...', '..#....###..', '.#......###.', '............']
	}
];

export const authorLinks = LINKS.filter((l) => l.url);

/** El dibujo como un solo trazado SVG: un cuadrado de 1 × 1 por píxel. */
export const pixelPath = (rows: readonly string[]): string =>
	rows.flatMap((row, y) => [...row].map((c, x) => (c === '#' ? `M${x} ${y}h1v1h-1z` : ''))).join('');
