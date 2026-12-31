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

// El permiso de Drive de las copias en la nube, el de cada cuenta. El token de renovación está cifrado en la base; el de acceso,
// solo en memoria. Cada vez se relee la cuenta: desconectar o cambiar la credencial
// vale al instante.

var (
	// ErrNoDrive: la cuenta no tiene Drive conectado.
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

// Drive dice cómo está la conexión de una cuenta y con qué correo.
func (s *Service) Drive(ctx context.Context, userID string) (state, email string, err error) {
	g, err := s.driveAccount(ctx, userID)
	if errors.Is(err, ErrNoDrive) {
		return store.DriveOff, "", nil
	}
	return g.DriveState, g.Email, err
}

// driveAccount es el vínculo con Drive de una cuenta, o ErrNoDrive.
func (s *Service) driveAccount(ctx context.Context, userID string) (store.GoogleAccount, error) {
	g, err := s.store.GoogleByUser(ctx, userID)
	if errors.Is(err, store.ErrNotFound) || (err == nil && g.DriveState == store.DriveOff) {
		return store.GoogleAccount{}, ErrNoDrive
	}
	return g, err
}

// DriveToken devuelve el acceso al Drive de una cuenta.
func (s *Service) DriveToken(ctx context.Context, userID string) (DriveAccess, error) {
	g, err := s.driveAccount(ctx, userID)
	switch {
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
	if c := s.drive[userID]; c.sealed == g.SealedRefresh && c.access.Credential == cred && c.access.Expires.Sub(s.Google.Now()) > driveMargin {
		s.driveMu.Unlock()
		return c.access, nil
	}
	gen := s.driveGen
	s.driveMu.Unlock()
	tokens, err := s.Google.Refresh(ctx, cred, refresh)
	if errors.Is(err, google.ErrInvalidGrant) {
		return broken()
	}
	if err != nil {
		return DriveAccess{}, fmt.Errorf("%w: %w", ErrGoogleUnreachable, err)
	}
	// Se relee: pudo desconectarse o cambiar la credencial mientras Google contestaba.
	now, err := s.driveAccount(ctx, userID)
	if err != nil || now.SealedRefresh != g.SealedRefresh {
		return DriveAccess{}, ErrNoDrive
	}
	if now.DriveState != store.DriveOK {
		return DriveAccess{}, ErrDriveBroken
	}
	out := DriveAccess{Credential: cred, Access: tokens.Access, Refresh: refresh, Expires: s.Google.Now().Add(tokens.ExpiresIn)}
	s.driveMu.Lock()
	if s.driveGen == gen {
		if s.drive == nil {
			s.drive = map[string]cachedDrive{}
		}
		s.drive[userID] = cachedDrive{g.SealedRefresh, out}
	}
	s.driveMu.Unlock()
	return out, nil
}

// DisconnectDrive olvida el permiso de Drive de una cuenta y anula sus intentos de vincular a medias, para que
// ninguno lo vuelva a conectar después.
func (s *Service) DisconnectDrive(ctx context.Context, userID string) error {
	s.pending.cancelDrive(userID)
	err := s.store.DisconnectDrive(ctx, userID)
	s.forgetDrive(userID)
	return err
}

func (s *Service) forgetDrive(userID string) {
	s.driveMu.Lock()
	defer s.driveMu.Unlock()
	delete(s.drive, userID)
	s.driveGen++
}

// UnlinkGoogle olvida el vínculo de una cuenta con Google e indica si existía. Anula antes sus intentos a medias, para que
// ninguno lo vuelva a guardar, y no deja su permiso de Drive en memoria.
func (s *Service) UnlinkGoogle(ctx context.Context, userID string) (bool, error) {
	s.pending.cancelWhere(func(a *googleAttempt) bool { return a.userID == userID })
	removed, err := s.store.UnlinkGoogle(ctx, userID)
	s.forgetDrive(userID)
	return removed, err
}

// cancelDrive anula los intentos de una cuenta que piden Drive, esperando al que esté confirmándose.
func (p *googleAttempts) cancelDrive(userID string) {
	p.cancelWhere(func(a *googleAttempt) bool { return a.drive && a.userID == userID })
}
