package store

import (
	"context"
	"database/sql"
	"errors"
)

// TOTP es el segundo factor de una cuenta. Secret va cifrado por la capa de autenticación.
type TOTP struct {
	Secret    string
	Confirmed bool
	LastStep  int64
	// CodesLeft son los códigos de recuperación sin usar.
	CodesLeft int
}

// TOTP lee el segundo factor de una cuenta. Da ErrNotFound si no tiene.
func (s *Store) TOTP(ctx context.Context, userID string) (TOTP, error) {
	var t TOTP
	err := s.db.QueryRowContext(ctx, `SELECT secret, confirmed, last_step, (SELECT count(*) FROM recovery_codes c WHERE c.user_id = totp.user_id)
		FROM totp WHERE user_id = ?`, userID).Scan(&t.Secret, &t.Confirmed, &t.LastStep, &t.CodesLeft)
	return t, mapError(err)
}

// BeginTOTP guarda un segundo factor sin confirmar. Da ErrDuplicate si ya hay uno activo.
func (s *Store) BeginTOTP(ctx context.Context, userID, secret string, nowMS int64) error {
	err := needRow(s.db.ExecContext(ctx, `INSERT INTO totp (user_id, secret, confirmed, last_step, created_at) VALUES (?, ?, 0, 0, ?)
		ON CONFLICT (user_id) DO UPDATE SET secret = excluded.secret, last_step = 0, created_at = excluded.created_at WHERE confirmed = 0`,
		userID, secret, nowMS))
	if errors.Is(err, ErrNotFound) {
		return ErrDuplicate
	}
	return err
}

// ConfirmTOTP activa el segundo factor, guarda sus códigos de recuperación y cierra las
// sesiones de la cuenta menos keepToken.
func (s *Store) ConfirmTOTP(ctx context.Context, userID string, step int64, codes []string, keepToken string) error {
	return s.tx(ctx, func(tx *sql.Tx) error {
		if err := needRow(tx.ExecContext(ctx, "UPDATE totp SET confirmed = 1, last_step = ? WHERE user_id = ? AND confirmed = 0", step, userID)); err != nil {
			return err
		}
		if err := replaceCodes(ctx, tx, userID, codes); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, "DELETE FROM sessions WHERE user_id = ? AND token_hash <> ?", userID, keepToken)
		return err
	})
}

func replaceCodes(ctx context.Context, tx *sql.Tx, userID string, codes []string) error {
	if _, err := tx.ExecContext(ctx, "DELETE FROM recovery_codes WHERE user_id = ?", userID); err != nil {
		return err
	}
	for _, c := range codes {
		if _, err := tx.ExecContext(ctx, "INSERT INTO recovery_codes (user_id, code_hash) VALUES (?, ?)", userID, c); err != nil {
			return err
		}
	}
	return nil
}

// ReplaceRecoveryCodes invalida los códigos anteriores y guarda otros.
func (s *Store) ReplaceRecoveryCodes(ctx context.Context, userID string, codes []string) error {
	return s.tx(ctx, func(tx *sql.Tx) error { return replaceCodes(ctx, tx, userID, codes) })
}

// UseTOTPStep gasta un código: solo vale si es más nuevo que el último usado. Es atómico, así
// que el mismo código no sirve dos veces ni en peticiones simultáneas.
func (s *Store) UseTOTPStep(ctx context.Context, userID string, step int64) error {
	return needRow(s.db.ExecContext(ctx, "UPDATE totp SET last_step = ? WHERE user_id = ? AND last_step < ?", step, userID, step))
}

// UseRecoveryCode gasta un código de recuperación. Da ErrNotFound si no existe o ya se usó.
func (s *Store) UseRecoveryCode(ctx context.Context, userID, hash string) error {
	return needRow(s.db.ExecContext(ctx, "DELETE FROM recovery_codes WHERE user_id = ? AND code_hash = ?", userID, hash))
}

// DeleteTOTP quita el segundo factor y cierra las sesiones de la cuenta menos keepToken.
func (s *Store) DeleteTOTP(ctx context.Context, userID, keepToken string) error {
	return s.tx(ctx, func(tx *sql.Tx) error {
		if err := needRow(tx.ExecContext(ctx, "DELETE FROM totp WHERE user_id = ?", userID)); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "DELETE FROM recovery_codes WHERE user_id = ?", userID); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, "DELETE FROM sessions WHERE user_id = ? AND token_hash <> ?", userID, keepToken)
		return err
	})
}

// UsersWithTOTP devuelve qué cuentas tienen el segundo factor activo.
func (s *Store) UsersWithTOTP(ctx context.Context) (map[string]bool, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT user_id FROM totp WHERE confirmed = 1")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]bool{}
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out[id] = true
	}
	return out, rows.Err()
}
