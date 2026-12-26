package instance

import (
	"sync/atomic"
	"testing"

	"github.com/skulls562/colmena/internal/template"
)

func TestSleepTurnsWakeOnAndListens(t *testing.T) {
	f := setup(t)
	f.opts.Installer.Register(template.MinecraftServer, &fakeMinecraft{exe: f.opts.Exe})
	f.opts.Doors = (&doorman{}).do
	var listening atomic.Int32
	f.opts.Sleepers = func(Door, Waker) (func(), error) {
		listening.Add(1)
		return func() { listening.Add(-1) }, nil
	}
	id := f.minecraft()
	v, err := f.Sleep(id)
	if err != nil {
		t.Fatal(err)
	}
	i, _ := f.Get(id)
	if !v.Asleep || !v.CanSleep || v.State != StateStopped || listening.Load() != 1 {
		t.Fatalf("no quedó dormida: %+v, escuchando %d", v, listening.Load())
	}
	if w := i.Wake(); !w.On || w.IdleMinutes != DefaultIdleMinutes {
		t.Errorf("la opción quedó %+v", w)
	}
	// Repetirlo no abre el puerto dos veces.
	if _, err := f.Sleep(id); err != nil || listening.Load() != 1 {
		t.Errorf("repetir: %v, escuchando %d", err, listening.Load())
	}
	// En marcha: se apaga y vuelve a escuchar.
	if _, err := f.Start(id); err != nil {
		t.Fatal(err)
	}
	if _, err := f.Sleep(id); err != nil {
		t.Fatal(err)
	}
	f.until(id, "dormida otra vez", func(v View) bool { return v.State == StateStopped && v.Asleep })
}

func TestSleepNeedsSupport(t *testing.T) {
	f := setup(t)
	f.opts.Installer.Register(template.MinecraftServer, &fakeMinecraft{exe: f.opts.Exe})
	f.opts.Doors = (&doorman{}).do
	id := f.minecraft() // sin Sleepers no hay quien atienda el puerto
	if f.view(id).CanSleep {
		t.Error("no debería ofrecerlo")
	}
	if _, err := f.Sleep(id); err == nil {
		t.Error("debería fallar")
	}
}
