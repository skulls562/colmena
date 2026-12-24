package curseforge

import (
	"context"
	"fmt"
	"sync"

	"github.com/skulls562/colmena/internal/fault"
)

const (
	settingKey = "minecraft.curseforge_key"
	secretName = "curseforge"
)

// Settings guarda ajustes. Es store.Store.
type Settings interface {
	Setting(ctx context.Context, key string) (string, error)
	SetSetting(ctx context.Context, key, value string) error
}

// Sealer cifra secretos. Es auth.Service.
type Sealer interface {
	SealSecret(name, secret string) string
	OpenSecret(name, sealed string) (string, error)
}

// Key es la clave del usuario. Se guarda cifrada y no sale de aquí salvo hacia CurseForge.
type Key struct {
	settings Settings
	sealer   Sealer

	mu    sync.RWMutex
	value string
}

// LoadKey lee la clave guardada, si hay. Si no se puede descifrar, porque cambió session.key,
// devuelve una vacía junto al error: basta con volver a ponerla.
func LoadKey(ctx context.Context, settings Settings, sealer Sealer) (*Key, error) {
	k := &Key{settings: settings, sealer: sealer}
	sealed, err := settings.Setting(ctx, settingKey)
	if err != nil || sealed == "" {
		return k, err
	}
	value, err := sealer.OpenSecret(secretName, sealed)
	if err != nil {
		return k, fmt.Errorf("la clave de %s guardada no se puede leer; vuelve a ponerla en Ajustes: %w", name, err)
	}
	k.value = value
	return k, nil
}

// Get devuelve la clave, vacía si no hay.
func (k *Key) Get() string {
	k.mu.RLock()
	defer k.mu.RUnlock()
	return k.value
}

// Set guarda otra clave; vacía la borra.
func (k *Key) Set(ctx context.Context, value string) error {
	if value != "" && !ValidKey(value) {
		return fault.Invalid("key", "eso no parece una clave de %s", name)
	}
	sealed := ""
	if value != "" {
		sealed = k.sealer.SealSecret(secretName, value)
	}
	k.mu.Lock()
	defer k.mu.Unlock()
	if err := k.settings.SetSetting(ctx, settingKey, sealed); err != nil {
		return err
	}
	k.value = value
	return nil
}
