package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"

	"github.com/skulls562/colmena/internal/discord"
)

const (
	tokenName = "discord-token"
	// credentialsEnv es donde systemd deja lo que se le pasa con LoadCredential.
	credentialsEnv = "CREDENTIALS_DIRECTORY"
	maxTokenFile   = 512
)

// tokenFile es de dónde se lee el token si no se dice otra cosa.
func tokenFile(data string) string {
	if dir := os.Getenv(credentialsEnv); dir != "" {
		return filepath.Join(dir, tokenName)
	}
	return filepath.Join(data, tokenName)
}

// readToken lee el token de un archivo que no puedan leer otros usuarios. Ningún error repite su contenido.
func readToken(name string) (discord.Token, error) {
	f, err := os.Open(name)
	if errors.Is(err, os.ErrNotExist) {
		return discord.Token{}, fmt.Errorf("falta el token del bot: guárdalo en %s, con permisos 600", name)
	}
	if err != nil {
		return discord.Token{}, fmt.Errorf("abrir el token del bot: %w", err)
	}
	defer f.Close()
	info, err := f.Stat() // del archivo ya abierto: nadie lo puede cambiar entre medias
	if err != nil {
		return discord.Token{}, err
	}
	if !info.Mode().IsRegular() || info.Size() > maxTokenFile {
		return discord.Token{}, fmt.Errorf("%s no parece un archivo con un token", name)
	}
	// systemd enseña sus credenciales con permiso de grupo, por la lista de acceso que les pone. Windows no tiene estos
	// permisos.
	others := os.FileMode(0o077)
	if dir := os.Getenv(credentialsEnv); dir != "" && filepath.Dir(name) == filepath.Clean(dir) {
		others = 0o007
	}
	if runtime.GOOS != "windows" && info.Mode().Perm()&others != 0 {
		return discord.Token{}, fmt.Errorf("otros usuarios pueden leer %s; protégelo con «chmod 600 %s»", name, name)
	}
	data, err := io.ReadAll(io.LimitReader(f, maxTokenFile))
	if err != nil {
		return discord.Token{}, fmt.Errorf("leer el token del bot: %w", err)
	}
	return discord.NewToken(string(data)), nil
}
