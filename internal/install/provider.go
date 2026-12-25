package install

import (
	"context"
	"fmt"
	"os"

	"github.com/skulls562/colmena/internal/template"
)

// Provider hace el trabajo de un paso provider. Los hay solo en el código de Colmena: la
// plantilla los elige por su nombre (ver internal/template).
type Provider interface {
	// Install prepara la instancia. Se puede repetir sobre una ya instalada.
	Install(ctx context.Context, job Job) error
	// Prepare se llama antes de cada encendido y dice qué lanzar. No puede usar la red: quien
	// llama tiene la instancia bloqueada.
	Prepare(job Job) (Command, error)
}

// Job es una instancia sobre la que trabaja un proveedor.
type Job struct {
	Instance string
	// Dir es la carpeta de la instancia, y Root, la misma, abierta sin poder salir de ella.
	Dir    string
	Root   *os.Root
	Params map[string]string
	Limits template.Limits
	// Loopback pide que el juego escuche solo en este equipo. Solo cuenta en Prepare.
	Loopback bool
	// RealIP pide que el juego acepte de quien se conecte la dirección real de cada jugador, con una cabecera
	// PROXY. Solo vale junto a Loopback: si no, cualquiera de la red podría inventarla.
	RealIP bool
	// Step anuncia la etapa que empieza. Solo durante Install.
	Step func(string)
	// Fetch descarga un archivo en Root comprobando su huella. Solo durante Install.
	Fetch func(context.Context, File) error
}

// Command es el programa que arranca el juego, con ruta absoluta, y sus opciones.
type Command struct {
	Path string
	Args []string
	// Listen es la dirección de este equipo que el usuario eligió para los jugadores; vacía, todas.
	Listen string
	// RealIP confirma que el juego exige la cabecera PROXY; false si no se pidió o no la entiende.
	RealIP bool
}

// Register añade un proveedor. Se llama al montar Colmena, antes de usar el Installer.
func (in *Installer) Register(name string, p Provider) { in.providers[name] = p }

func (in *Installer) job(root *os.Root, dir string, t *template.Template, c template.Context, step template.Provider) (Provider, Job, error) {
	p, ok := in.providers[step.Name]
	if !ok {
		return nil, Job{}, fmt.Errorf("este Colmena no incluye el proveedor «%s»", step.Name)
	}
	params, err := t.ExpandParams(step, c)
	return p, Job{Instance: c.InstanceID, Dir: dir, Root: root, Params: params, Limits: c.Limits, Loopback: c.Loopback, RealIP: c.RealIP}, err
}

// Prepare pregunta al proveedor de la plantilla qué lanzar. Llámalo solo si el arranque usa uno.
func (in *Installer) Prepare(dir string, t *template.Template, c template.Context) (Command, error) {
	step, ok := t.Provider()
	if !ok {
		return Command{}, fmt.Errorf("la plantilla «%s» no tiene proveedor", t.ID)
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return Command{}, fmt.Errorf("abrir la carpeta de la instancia: %w", err)
	}
	defer root.Close()
	p, job, err := in.job(root, dir, t, c, step)
	if err != nil {
		return Command{}, err
	}
	return p.Prepare(job)
}
