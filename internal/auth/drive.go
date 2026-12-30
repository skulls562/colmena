package auth

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/skulls562/colmena/internal/fault"
	"github.com/skulls562/colmena/internal/google"
	"github.com/skulls562/colmena/internal/store"
)

// El permiso de Drive de las copias en la nube. El token de renovación está cifrado en la base; el de acceso,
// solo en memoria. Cada vez se relee la cuenta: desconectar o cambiar la credencial
// vale al instante.

var (
	// ErrNoDrive: ninguna cuenta tiene Drive conectado.
	ErrNoDrive = fault.WithCode(fault.Conflict("no hay ninguna cuenta de Google Drive conectada"), "cloud.no_drive", nil)
	// ErrDriveBroken: el permiso guardado ya no vale.
	ErrDriveBroken = fault.WithCode(fault.Conflict("Google Drive dejó de aceptar el permiso: vuelve a conectar la cuenta"), "cloud.drive_broken", nil)
)

// driveMargin es lo que le tiene que quedar a un token de acceso para volver a usarlo.
const driveMargin = 10 * time.Minute

// DriveAccess es lo que hace falta para usar Drive. Es secreto: no sale por la API, el registro ni la auditoría.
type DriveAccess struct {
	Credential google.Credential
	Access     string
	Refresh    string
	Expires    time.Time
}

type cachedDrive struct {
	sealed string
	access DriveAccess
}

// Drive dice cómo está la conexión y con qué correo.
func (s *Service) Drive(ctx context.Context) (state, email string, err error) {
	g, err := s.store.DriveAccount(ctx)
	if errors.Is(err, store.ErrNotFound) {
		return store.DriveOff, "", nil
	}
	return g.DriveState, g.Email, err
}

// DriveOwner es la cuenta que tiene Drive conectado, o "" si no hay ninguna.
func (s *Service) DriveOwner(ctx context.Context) (string, error) {
	g, err := s.store.DriveAccount(ctx)
	if errors.Is(err, store.ErrNotFound) {
		return "", nil
	}
	return g.UserID, err
}

// DriveToken devuelve el acceso a Drive de la cuenta conectada.
func (s *Service) DriveToken(ctx context.Context) (DriveAccess, error) {
	g, err := s.store.DriveAccount(ctx)
	switch {
	case errors.Is(err, store.ErrNotFound):
		return DriveAccess{}, ErrNoDrive
	case err != nil:
		return DriveAccess{}, err
	case g.DriveState != store.DriveOK:
		return DriveAccess{}, ErrDriveBroken
	}
	broken := func() (DriveAccess, error) {
		return DriveAccess{}, errors.Join(ErrDriveBroken, s.store.BreakDriveOf(ctx, g.UserID, g.SealedRefresh))
	}
	refresh, err := s.OpenSecret("google.refresh."+g.UserID, g.SealedRefresh)
	if err != nil { // cambió session.key
		return broken()
	}
	var cred google.Credential
	if token, ok := strings.CutPrefix(refresh, desktopRefresh); ok {
		refresh = token
		cred, _, err = s.desktop(ctx)
	} else {
		cred, _, err = s.GoogleCredential(ctx)
	}
	if err != nil {
		return DriveAccess{}, err
	}
	if cred.Validate() != nil {
		return DriveAccess{}, ErrGoogleOff
	}
	s.driveMu.Lock()
	defer s.driveMu.Unlock()
	if c := s.drive; c.sealed == g.SealedRefresh && c.access.Credential == cred && c.access.Expires.Sub(s.Google.Now()) > driveMargin {
		return c.access, nil
	}
	tokens, err := s.Google.Refresh(ctx, cred, refresh)
	if errors.Is(err, google.ErrInvalidGrant) {
		return broken()
	}
	if err != nil {
		return DriveAccess{}, fmt.Errorf("%w: %w", ErrGoogleUnreachable, err)
	}
	// Se relee: pudo desconectarse mientras Google contestaba.
	if now, err := s.store.DriveAccount(ctx); err != nil || now.SealedRefresh != g.SealedRefresh {
		return DriveAccess{}, ErrNoDrive
	}
	out := DriveAccess{Credential: cred, Access: tokens.Access, Refresh: refresh, Expires: s.Google.Now().Add(tokens.ExpiresIn)}
	s.drive = cachedDrive{g.SealedRefresh, out}
	return out, nil
}

// DisconnectDrive olvida los permisos de Drive y anula los intentos de vincular que estén a medias, para que
// ninguno lo vuelva a conectar después.
func (s *Service) DisconnectDrive(ctx context.Context) error {
	s.pending.cancelDrive()
	s.driveMu.Lock()
	s.drive = cachedDrive{}
	s.driveMu.Unlock()
	return s.store.DisconnectDrive(ctx)
}

// cancelDrive anula los intentos que piden Drive, esperando al que esté confirmándose.
func (p *googleAttempts) cancelDrive() {
	p.cancelWhere(func(a *googleAttempt) bool { return a.drive })
}
