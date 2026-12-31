package tandem

import (
	"testing"
	"time"

	"github.com/skulls562/colmena/internal/store"
)

func TestSameServerOnTwoComputers(t *testing.T) {
	for name, skew := range map[string]time.Duration{"en hora": 0, "adelantado": 5 * time.Hour, "atrasado años": -8 * 365 * 24 * time.Hour} {
		t.Run(name, func(t *testing.T) {
			d, sala, portatil, a, b := dos(t, skew)
			if portatil.read(b, "mundo/region/r.0.0.mca") != "v1" || portatil.read(b, "cache/x") != "(no está)" {
				t.Error("no llegó igual")
			}
			if tr := portatil.inst(b).Travel(); tr.Secrets["clave"] != "s3creta" || tr.Name != "Mundo de casa" {
				t.Errorf("ajustes: %+v", tr)
			}
			must(t, portatil.enciende(b, ""))
			if w := sala.where(a); w != WhereElsewhere {
				t.Errorf("la sala lo ve %s", w)
			}
			if st := sala.Status(a, true); st.Device != "Portátil" {
				t.Errorf("%+v", st)
			}
			if err := sala.enciende(a, ""); code(err) != "sync.elsewhere" {
				t.Errorf("encender en los dos: %v", err)
			}
			if err := sala.enciende(a, "takeover"); code(err) != "sync.elsewhere" {
				t.Errorf("no se quita el turno a quien sigue: %v", err)
			}
			// Con el juego encendido se guarda cada pocos minutos, y solo lo que cambió.
			portatil.write(b, "mundo/region/r.0.1.mca", "v2")
			packs := len(d.Names("sync/data"))
			pasa(7*time.Minute, portatil)
			if n := len(d.Names("sync/data")); n != packs+2 {
				t.Errorf("un punto son un paquete y su descripción, no %d archivos", n-packs)
			}
			pasa(20*time.Minute, portatil)
			if n := len(d.Names("sync/data")); n != packs+2 {
				t.Error("sin cambios no se sube nada")
			}
			portatil.write(b, "server.properties", "x=2")
			portatil.sube(b)
			if w := sala.where(a); w != WhereNone {
				t.Errorf("apagado se ve %s", w)
			}
			must(t, sala.enciende(a, ""))
			if sala.read(a, "server.properties") != "x=2" || sala.read(a, "mundo/region/r.0.1.mca") != "v2" || sala.read(a, "cache/x") != "no viaja" {
				t.Error("la sala no tiene lo último")
			}
			if len(sala.aparte(a))+len(portatil.aparte(b)) != 0 {
				t.Error("no hacían falta copias aparte")
			}
		})
	}
}

// Los dos pulsan encender a la vez, y cada uno tarda en ver lo que sube el otro.
func TestStartRace(t *testing.T) {
	d, sala, portatil, a, b := dos(t, 0)
	d.Set(func(d *cloudDrive) { d.Lag = 4 * time.Second })
	for n := range 6 {
		d.Advance(time.Minute)
		out := make(chan error, 2)
		go func() { out <- sala.enciende(a, "") }()
		go func() { out <- portatil.enciende(b, "") }()
		one, two := <-out, <-out
		on := 0
		if sala.inst(a).Online() {
			on++
		}
		if portatil.inst(b).Online() {
			on++
		}
		if on > 1 || (one == nil && two == nil) {
			t.Fatalf("vuelta %d: %d encendidos (%v, %v)", n, on, one, two)
		}
		if on == 1 {
			for p, id := range map[*pc]string{sala: a, portatil: b} {
				if p.inst(id).Online() {
					p.sube(id)
				}
			}
		}
		pasa(3*time.Minute, sala, portatil)
	}
}

func TestTakeOverAndComeBack(t *testing.T) {
	for name, noDates := range map[string]bool{"con fechas": false, "sin fechas": true} {
		t.Run(name, func(t *testing.T) {
			d, sala, portatil, a, b := dos(t, -3*time.Hour)
			d.Set(func(d *cloudDrive) { d.NoDates = noDates })
			must(t, sala.enciende(a, ""))
			sala.write(a, "mundo/region/r.0.0.mca", "guardado")
			pasa(7*time.Minute, sala, portatil)
			sala.net.Offline(true)
			sala.write(a, "mundo/region/r.0.0.mca", "jugado sin conexión")
			pasa(2*time.Minute, sala)
			if err := portatil.enciende(b, "takeover"); err == nil {
				t.Fatal("con dos minutos de silencio no se puede tomar")
			}
			for range 5 {
				pasa(2*time.Minute, sala)
				portatil.where(b)
			}
			if !sala.inst(a).Online() || sala.Status(a, true).OfflineSince == nil {
				t.Error("sin conexión se sigue jugando, y se dice")
			}
			if err := portatil.enciende(b, ""); code(err) != "sync.stale" {
				t.Errorf("sin confirmar no se toma: %v", err)
			}
			if w := portatil.where(b); w != WhereStale {
				t.Errorf("se ve %s", w)
			}
			must(t, portatil.enciende(b, "takeover"))
			if got := portatil.read(b, "mundo/region/r.0.0.mca"); got != "guardado" {
				t.Errorf("parte del último punto: %q", got)
			}
			portatil.write(b, "mundo/region/r.0.0.mca", "del portátil")

			// La sala vuelve: se apaga, guarda aparte lo suyo y no toca nada más.
			sala.net.Offline(false)
			pasa(3*time.Minute, sala, portatil)
			if sala.inst(a).Online() {
				t.Error("no puede haber dos encendidos")
			}
			apart := sala.aparte(a)
			if len(apart) != 1 || sala.read(apart[0], "mundo/region/r.0.0.mca") != "jugado sin conexión" {
				t.Fatalf("falta la copia aparte: %v", apart)
			}
			if v := sala.inst(apart[0]).View(); v.State != instanceStopped || sala.get(apart[0]) != nil {
				t.Errorf("%+v", v)
			}
			if err := sala.enciende(a, ""); code(err) != "sync.elsewhere" && code(err) != "sync.checking" {
				t.Errorf("%v", err)
			}
			portatil.sube(b)
			must(t, sala.enciende(a, ""))
			if got := sala.read(a, "mundo/region/r.0.0.mca"); got != "del portátil" {
				t.Errorf("%q", got)
			}
			if len(sala.aparte(a)) != 1 {
				t.Error("lo mismo no se guarda aparte dos veces")
			}
		})
	}
}

func TestInterruptedUpload(t *testing.T) {
	for _, stored := range []bool{false, true} {
		for _, what := range []string{"pack.", "point.", "free."} {
			t.Run(what, func(t *testing.T) {
				_, sala, portatil, a, b := dos(t, 0)
				must(t, sala.enciende(a, ""))
				sala.write(a, "mundo/region/r.0.0.mca", "nuevo")
				sala.net.Fail(func(op, name string) (error, bool) {
					if op == "put" && contains(name, what) {
						return errCut, stored
					}
					return nil, true
				})
				sala.apaga(a)
				pasa(2*time.Minute, sala)
				if sala.Status(a, true).Problem == nil {
					t.Error("hay que decir que no se pudo subir")
				}
				// A medias, el otro equipo no ve nada raro: o espera, o tiene lo de antes entero.
				if err := portatil.enciende(b, ""); err != nil {
					if portatil.read(b, "mundo/region/r.0.0.mca") != "v1" {
						t.Error("no debía cambiar nada")
					}
				} else if portatil.read(b, "mundo/region/r.0.0.mca") != "nuevo" {
					t.Error("si se puede encender es con lo último")
				} else {
					return // la nota de soltar sí llegó: el turno es ya del portátil
				}
				// Se va la luz, vuelve y termina donde iba.
				sala.close()
				sala.net.Fail(nil)
				sala.open()
				pasa(2*time.Minute, sala)
				must(t, portatil.enciende(b, ""))
				if got := portatil.read(b, "mundo/region/r.0.0.mca"); got != "nuevo" {
					t.Errorf("%q", got)
				}
				if len(sala.aparte(a)) != 0 {
					t.Error("sobra una copia aparte")
				}
			})
		}
	}
}

func TestStartWithoutInternet(t *testing.T) {
	_, sala, portatil, a, b := dos(t, 0)
	sala.net.Offline(true)
	if err := sala.enciende(a, ""); code(err) != "sync.offline" {
		t.Fatalf("%v", err)
	}
	must(t, sala.enciende(a, "offline"))
	sala.write(a, "mundo/region/r.0.0.mca", "en el bus")
	pasa(3*time.Minute, sala)
	if !sala.Status(a, true).Loose {
		t.Error("hay que decir que no se comprobó")
	}
	// Nadie lo usó mientras: al volver sigue siendo lo último.
	sala.net.Offline(false)
	pasa(3*time.Minute, sala)
	if !sala.inst(a).Online() || sala.Service.read(sala.get(a)).Held == nil {
		t.Fatalf("debía recuperar el turno: %+v %v", sala.Service.read(sala.get(a)), sala.get(a).problem)
	}
	sala.sube(a)
	must(t, portatil.enciende(b, ""))
	if got := portatil.read(b, "mundo/region/r.0.0.mca"); got != "en el bus" {
		t.Errorf("%q", got)
	}
	portatil.sube(b)

	// Ahora sí lo usó el otro: lo de aquí va aparte.
	sala.net.Offline(true)
	pasa(4*time.Minute, sala)
	must(t, sala.enciende(a, "offline"))
	sala.write(a, "mundo/region/r.0.0.mca", "en el avión")
	must(t, portatil.enciende(b, ""))
	portatil.write(b, "mundo/region/r.0.0.mca", "en casa")
	sala.net.Offline(false)
	pasa(3*time.Minute, sala, portatil)
	if apart := sala.aparte(a); sala.inst(a).Online() || len(apart) != 1 || sala.read(apart[0], "mundo/region/r.0.0.mca") != "en el avión" {
		t.Errorf("encendido %v, aparte %v", sala.inst(a).Online(), apart)
	}
}

// Quien ya tenía el turno sigue pudiendo reiniciar sin Internet.
func TestHolderRestartsOffline(t *testing.T) {
	_, sala, _, a, _ := dos(t, 0)
	must(t, sala.enciende(a, ""))
	sala.net.Offline(true)
	pasa(5*time.Minute, sala)
	sala.apaga(a)
	must(t, sala.enciende(a, ""))
}

func TestLocalChangesWhileOff(t *testing.T) {
	_, sala, portatil, a, b := dos(t, 0)
	// Cambios hechos apagado y nada nuevo en la nube: valen y se suben.
	sala.write(a, "server.properties", "editado")
	must(t, sala.enciende(a, ""))
	if sala.read(a, "server.properties") != "editado" || len(sala.aparte(a)) != 0 {
		t.Error("lo de aquí partía de lo último")
	}
	sala.sube(a)
	// Cambios hechos apagado y además algo nuevo en la nube: se conservan los dos.
	portatil.write(b, "server.properties", "otro")
	must(t, portatil.enciende(b, ""))
	apart := portatil.aparte(b)
	if len(apart) != 1 || portatil.read(apart[0], "server.properties") != "otro" || portatil.read(b, "server.properties") != "editado" {
		t.Errorf("aparte %v, aquí %q", apart, portatil.read(b, "server.properties"))
	}
}

func TestFullCloudKeepsPlaying(t *testing.T) {
	d, sala, _, a, _ := dos(t, 0)
	must(t, sala.enciende(a, ""))
	sala.write(a, "mundo/region/r.0.0.mca", "no cabe")
	d.Set(func(d *cloudDrive) { d.Limit = 1 << 20 })
	pasa(8*time.Minute, sala)
	if p := sala.Status(a, true).Problem; p == nil || p.Code != "cloud.full" {
		t.Errorf("%+v", p)
	}
	if !sala.inst(a).Online() {
		t.Error("el juego sigue")
	}
	d.Set(func(d *cloudDrive) { d.Limit = 0 })
	pasa(20*time.Minute, sala)
	if p := sala.Status(a, true).Problem; p != nil {
		t.Errorf("%+v", p)
	}
}

// Con algo estropeado en la nube no se toca nada de este equipo.
func TestDamagedCloudTouchesNothing(t *testing.T) {
	for _, what := range []string{"pack.", "point."} {
		d, sala, portatil, a, b := dos(t, 0)
		must(t, sala.enciende(a, ""))
		sala.write(a, "mundo/region/r.0.0.mca", "v2")
		sala.sube(a)
		d.Edit(func(name string, data []byte) []byte {
			if contains(name, what) {
				data = append([]byte{}, data...)
				data[len(data)/2] ^= 0xff
			}
			return data
		})
		if err := portatil.enciende(b, ""); code(err) != "sync.bad_point" {
			t.Errorf("%s: %v", what, err)
		}
		if portatil.read(b, "mundo/region/r.0.0.mca") != "v1" || portatil.inst(b).Online() || len(portatil.aparte(b)) != 0 {
			t.Error("no debía cambiar nada")
		}
		if l := portatil.Service.read(portatil.get(b)); l.Held != nil {
			t.Error("debía soltar el turno")
		}
	}
}

func TestEmptiedCloudTouchesNothing(t *testing.T) {
	d, sala, _, a, _ := dos(t, 0)
	d.Edit(func(string, []byte) []byte { return nil })
	if err := sala.enciende(a, ""); code(err) != "sync.behind" {
		t.Errorf("%v", err)
	}
	if sala.read(a, "mundo/region/r.0.0.mca") != "v1" {
		t.Error("lo de aquí sigue")
	}
}

// Un corte de luz justo después de tomar el turno y antes de traer lo último: no se puede subir lo viejo como nuevo.
func TestCrashBetweenClaimAndCatchUp(t *testing.T) {
	d, sala, portatil, a, b := dos(t, 0)
	must(t, sala.enciende(a, ""))
	sala.write(a, "mundo/region/r.0.0.mca", "v2")
	sala.sube(a)
	portatil.net.Fail(func(op, name string) (error, bool) {
		if op == "get" || contains(name, "free.") {
			return errCut, false
		}
		return nil, true
	})
	if err := portatil.enciende(b, ""); err == nil {
		t.Fatal("sin poder bajarlo no se enciende")
	}
	portatil.close()
	portatil.net.Fail(nil)
	portatil.open()
	points := len(d.Names("sync/data"))
	pasa(3*time.Minute, portatil)
	if len(d.Names("sync/data")) != points {
		t.Error("subió lo viejo")
	}
	must(t, portatil.enciende(b, ""))
	if got := portatil.read(b, "mundo/region/r.0.0.mca"); got != "v2" {
		t.Errorf("%q", got)
	}
}

func TestCloseFinishesUploading(t *testing.T) {
	_, sala, portatil, a, b := dos(t, 0)
	must(t, sala.enciende(a, ""))
	sala.write(a, "mundo/region/r.0.0.mca", "al cerrar")
	sala.Shutdown()
	sala.Tasks.Shutdown()
	sala.Manager.Shutdown(ctx)
	sala.Finish(ctx)
	must(t, portatil.enciende(b, ""))
	if got := portatil.read(b, "mundo/region/r.0.0.mca"); got != "al cerrar" {
		t.Errorf("%q", got)
	}
}

// Alguien copió la carpeta de datos de un equipo a otro: no pueden creer los dos que el turno es suyo.
func TestCopiedDataFolder(t *testing.T) {
	_, sala, portatil, a, _ := dos(t, 0)
	me, err := sala.Store.Setting(ctx, store.SyncDeviceSetting(user))
	must(t, err)
	must(t, sala.enciende(a, ""))
	before := sala.account(user).me.ID
	portatil.accounts = map[string]*account{}
	must(t, portatil.Store.SetSetting(ctx, store.SyncDeviceSetting(user), me))
	_ = portatil.pass(ctx, portatil.account(user))
	_ = portatil.pass(ctx, portatil.account(user))
	pasa(4*time.Minute, sala, portatil)
	if x, y := sala.account(user).me.ID, portatil.account(user).me.ID; x == y || (x == before && y == before) {
		t.Errorf("siguen con la misma identidad: %s %s", x, y)
	}
}

// Un latido antiguo que sobrevivió al límite de 20 arranques no debe disparar un falso «carpeta clonada»,
// pero una copia real hecha después de muchos arranques sí se sigue detectando.
func TestOldSurvivingBeatDoesNotTriggerFalseClone(t *testing.T) {
	d, sala, portatil, a, _ := dos(t, 0)
	must(t, sala.enciende(a, ""))
	origID := sala.account(user).me.ID
	// Los borrados de latidos fallan: el latido inicial sobrevive en Drive mientras pasan más de maxBoots arranques.
	sala.net.Fail(func(op, name string) (error, bool) {
		if op == "delete" && contains(name, "beat.") {
			return errCut, false
		}
		return nil, true
	})
	for range maxBoots + 2 {
		d.Advance(time.Minute)
		sala.account(user).fresh = false
		if err := sala.pass(ctx, sala.account(user)); err != nil {
			t.Fatalf("un latido viejo disparó rename: %v", err)
		}
	}
	if got := sala.account(user).me.ID; got != origID {
		t.Fatalf("cambió la identidad sin haber clonado: %s != %s", got, origID)
	}
	if l := sala.Service.read(sala.get(a)); l.Held == nil || l.Evicted || !sala.inst(a).Online() {
		t.Fatalf("desalojó el servidor por un latido viejo: %+v online=%v", l, sala.inst(a).Online())
	}

	// Ahora sí se clona la carpeta tras esos >20 arranques: debe detectarse de verdad.
	sala.net.Fail(nil)
	me, err := sala.Store.Setting(ctx, store.SyncDeviceSetting(user))
	must(t, err)
	portatil.accounts = map[string]*account{}
	must(t, portatil.Store.SetSetting(ctx, store.SyncDeviceSetting(user), me))
	d.Advance(time.Minute)
	_ = portatil.pass(ctx, portatil.account(user))
	_ = portatil.pass(ctx, portatil.account(user))
	pasa(4*time.Minute, sala, portatil)
	if x, y := sala.account(user).me.ID, portatil.account(user).me.ID; x == y || (x == origID && y == origID) {
		t.Errorf("no detectó la carpeta clonada tras >%d arranques: %s %s", maxBoots, x, y)
	}
}

func TestDisable(t *testing.T) {
	d, sala, portatil, a, b := dos(t, 0)
	must(t, sala.enciende(a, ""))
	must(t, sala.Disable(ctx, a))
	if !sala.inst(a).Online() || sala.Status(a, true).On {
		t.Error("dejar de sincronizar no apaga nada")
	}
	must(t, portatil.enciende(b, ""))
	portatil.sube(b)
	list, err := sala.Servers(ctx, user)
	must(t, err)
	if len(list) != 1 || list[0].Instance != "" || list[0].Name != "Mundo de casa" || list[0].SavedAt == nil {
		t.Errorf("%+v", list)
	}
	if err := portatil.Remove(ctx, user, list[0].Server); code(err) != "sync.still_on" {
		t.Errorf("%v", err)
	}
	must(t, portatil.Disable(ctx, b))
	must(t, sala.Remove(ctx, user, list[0].Server))
	if len(d.Names("sync/data")) != 0 || len(d.Trashed()) == 0 {
		t.Error("debía ir a la papelera")
	}
}

func TestDeletedServerLetsGo(t *testing.T) {
	_, sala, portatil, a, b := dos(t, 0)
	must(t, sala.enciende(a, ""))
	sala.apaga(a)
	must(t, sala.Manager.Delete(ctx, a))
	pasa(time.Minute, sala)
	must(t, portatil.enciende(b, ""))
}

// Un trabajo que ya reservó el servidor, como una actualización, no puede partir de algo viejo.
func TestTakeForJobs(t *testing.T) {
	_, sala, portatil, a, b := dos(t, 0)
	must(t, sala.enciende(a, ""))
	if err := portatil.Manager.Claim(ctx, b); code(err) != "sync.elsewhere" {
		t.Errorf("%v", err)
	}
	sala.write(a, "server.properties", "nuevo")
	sala.sube(a)
	if err := portatil.Manager.Claim(ctx, b); code(err) != "sync.newer" {
		t.Errorf("%v", err)
	}
	if err := sala.Manager.Claim(ctx, a); err != nil {
		t.Errorf("%v", err)
	}
}
