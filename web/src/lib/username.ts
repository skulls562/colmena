// Las mismas reglas que `internal/auth` para el nombre de una cuenta: un usuario o un correo. El servidor manda.
const NAME = /^[a-z0-9._-]{3,32}$/;
const EMAIL = /^[a-z0-9._%+-]{1,64}@([a-z0-9-]+\.)+[a-z]{2,}$/;

export function validName(input: string): boolean {
	const name = input.trim().toLowerCase();
	return NAME.test(name) || (name.length <= 254 && EMAIL.test(name));
}
