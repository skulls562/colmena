package api

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"slices"

	"github.com/skulls562/colmena/internal/mc/content"
	"github.com/skulls562/colmena/internal/mc/updates"
)

// sealBytes es cuántos bytes del hash forman un sello; igual que el de las recetas (24 hexadecimales).
const sealBytes = 12

// errPlanChanged es lo que recibe quien aplica con un sello que ya no es el del plan recalculado.
var errPlanChanged = &apiError{
	Status:      http.StatusConflict,
	Code:        "plan_changed",
	Message:     "lo que se aplicaría cambió desde que lo viste: vuelve a mirarlo y confirma de nuevo",
	Field:       "confirm",
	MessageCode: "api.plan_changed",
}

// seal resume un plan en un sello corto: cambia si cambia cualquiera de sus líneas.
func seal(lines ...string) string {
	h := sha256.New()
	for _, l := range lines {
		fmt.Fprintf(h, "%d:%s\n", len(l), l)
	}
	return hex.EncodeToString(h.Sum(nil)[:sealBytes])
}

// sealUpdates es el sello de una actualización de plugins o mods: qué se sube a qué versión y qué
// dependencias nuevas entran.
func sealUpdates(out content.UpdateResult) string {
	lines := []string{"content.update"}
	for _, u := range out.Updates {
		lines = append(lines, fmt.Sprintf("%s/%s/%s>%s/%s", u.Item.Source, u.Item.ID, u.Item.Version, u.To.ID, u.To.File.Sum))
	}
	for _, a := range out.Adds {
		lines = append(lines, "add/"+a)
	}
	return seal(lines...)
}

// sealSet es el sello de poner un conjunto: todo lo que cambiaría y lo que se quedaría fuera.
func sealSet(mode string, p content.SetPlan) string {
	lines := []string{setTask, mode}
	for _, x := range p.Install {
		lines = append(lines, fmt.Sprintf("install/%s/%s/%s/%s/%t", x.Source, x.Project.ID, x.Version.ID, x.Version.File.Sum, x.Enabled))
	}
	for _, u := range p.Change {
		lines = append(lines, fmt.Sprintf("change/%s/%s>%s/%s", u.Item.File, u.Item.SHA512, u.To.ID, u.To.File.Sum))
	}
	for what, list := range map[string][]content.Item{"enable": p.Enable, "disable": p.Disable, "remove": p.Remove, "manual": p.Manual} {
		for _, i := range list {
			lines = append(lines, what+"/"+i.File)
		}
	}
	for _, x := range p.Skipped {
		lines = append(lines, "skip/"+x.Name)
	}
	slices.Sort(lines[2:])
	return seal(lines...)
}

// sealPreview es el sello de un plan de cambios. No cuenta los riesgos: dependen de quién esté
// jugando en ese momento, no de lo que se instala.
func sealPreview(p updates.Preview) string {
	lines := []string{string(p.Kind), p.Title}
	for _, c := range p.Changes {
		lines = append(lines, fmt.Sprintf("%s/%s/%s/%s/%s", c.Action, c.Name, c.From, c.To, c.Detail))
	}
	for _, n := range p.Notes {
		lines = append(lines, "note/"+n)
	}
	return seal(lines...)
}

// checkSeal compara el sello que mandó el cliente con el del plan de ahora. Sin sello no comprueba
// nada: la interfaz que no lo manda sigue funcionando.
func checkSeal(confirm, now string) error {
	if confirm != "" && confirm != now {
		return errPlanChanged
	}
	return nil
}
