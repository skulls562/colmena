package tandem

import (
	"errors"
	"fmt"
	"math/rand/v2"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/skulls562/colmena/internal/cloud/cloudtest"
	"github.com/skulls562/colmena/internal/instance"
)

type cloudDrive = cloudtest.Drive

const instanceStopped = instance.StateStopped

var errCut = errors.New("connection reset")

func contains(s, part string) bool { return strings.Contains(s, part) }

// Órdenes al azar en dos equipos con cortes de red, cierres de golpe, tomas de control y relojes distintos. Cada cambio es
// un archivo nuevo: al final todos tienen que estar en algún servidor de alguno de los dos.
func TestNothingIsEverLost(t *testing.T) {
	seeds := uint64(6)
	if testing.Short() {
		seeds = 2
	}
	if n, err := strconv.ParseUint(os.Getenv("COLMENA_SEEDS"), 10, 64); err == nil {
		seeds = n // para una tanda larga a mano
	}
	for seed := range seeds {
		t.Run(fmt.Sprint(seed), func(t *testing.T) {
			t.Parallel()
			r := rand.New(rand.NewPCG(seed, 7))
			d, sala, portatil, a, b := dos(t, time.Duration(r.IntN(7)-3)*time.Hour)
			d.Set(func(d *cloudDrive) { d.Lag = time.Duration(r.IntN(8)) * time.Second })
			pcs, ids := []*pc{sala, portatil}, []string{a, b}
			written := map[string]string{}
			trace := []string{}
			for n := range 45 {
				k := r.IntN(2)
				p, id := pcs[k], ids[k]
				act := r.IntN(12)
				trace = append(trace, fmt.Sprintf("%s:%d", p.name, act))
				switch act {
				case 0, 1:
					_ = p.enciende(id, "")
				case 2:
					_ = p.enciende(id, "takeover")
				case 3:
					_ = p.enciende(id, "offline")
				case 4, 5:
					p.apaga(id)
				case 6:
					p.net.Offline(true)
				case 7:
					p.net.Offline(false)
				case 8:
					p.close()
					p.open()
				case 9:
					// Se corta a mitad, y a veces lo subido sí llegó.
					stored := r.IntN(2) == 0
					p.net.Fail(func(op, _ string) (error, bool) {
						if op != "list" && r.IntN(4) == 0 {
							return errCut, stored
						}
						return nil, true
					})
				default:
					name := fmt.Sprintf("mundo/%s-%d", id, n)
					p.write(id, name, name)
					written[name] = p.name
				}
				pasa(time.Duration(r.IntN(5))*time.Minute, pcs...)
				if a := sala.inst(ids[0]); a.Online() && portatil.inst(ids[1]).Online() {
					// Puede pasar un momento si uno no tiene red. Con red en los dos, no dura.
					sala.net.Offline(false)
					portatil.net.Offline(false)
					pasa(8*time.Minute, pcs...)
					if a.Online() && portatil.inst(ids[1]).Online() {
						t.Fatalf("dos encendidos a la vez: %v", trace)
					}
				}
			}
			for k, p := range pcs {
				p.net.Offline(false)
				p.apaga(ids[k])
			}
			pasa(20*time.Minute, pcs...)
			for name := range written {
				found := false
				for _, p := range pcs {
					for _, id := range p.Manager.IDs() {
						if _, err := os.Stat(filepath.Join(p.inst(id).Dir(), filepath.FromSlash(name))); err == nil {
							found = true
						}
					}
				}
				if !found {
					t.Errorf("se perdió %s, escrito en %s\n%v", name, written[name], trace)
				}
			}
			for k, p := range pcs {
				if l := p.Service.read(p.get(ids[k])); l.Held != nil || l.Trying != nil || l.Freeing != nil || l.Loose || l.Evicted {
					t.Errorf("%s se quedó atascado: %+v held %+v, problema %v, quieto %v\n%v", p.name, l, l.Held, p.get(ids[k]).problem, p.inst(ids[k]).Quiet(), trace)
				}
			}
			// Y los dos pueden seguir: nada se queda atascado.
			must(t, sala.enciende(a, ""))
			sala.sube(a)
			d.Advance(time.Minute) // hasta que se vea la nota de que lo soltó
			must(t, portatil.enciende(b, ""))
			t.Logf("copias aparte: %d y %d", len(sala.aparte(a)), len(portatil.aparte(b)))
		})
	}
}
