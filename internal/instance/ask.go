package instance

import "context"

// PublishRestart avisa a quien mira la instancia de en qué va un apagado o reinicio con aviso.
func (m *Manager) PublishRestart(id string, operation any) {
	if i, err := m.Get(id); err == nil {
		i.hub.PublishRestart(operation)
	}
}

// question es una pregunta al juego cuya respuesta no sale en la consola. La protege Instance.mu.
type question struct {
	take func(line string) (mine, last bool)
	done chan struct{}
	over bool
}

// answered dice si la línea era de la respuesta.
func (q *question) answered(line string) bool {
	if q == nil || q.over {
		return false
	}
	mine, last := q.take(line)
	if last {
		q.over = true
		close(q.done)
	}
	return mine
}

// Ask escribe un comando en la consola del juego sin que se vea, para que Colmena pueda medir algo cada
// poco sin llenarla. take recibe cada línea del juego, salvo el chat, y dice si es de la respuesta, que
// entonces no se enseña ni dispara tareas, y si es la última. Se le llama con la instancia bloqueada: solo
// debe mirar el texto. Vuelve con la última o cuando se cancela ctx. No admite dos preguntas a la vez.
func (i *Instance) Ask(ctx context.Context, command string, take func(line string) (mine, last bool)) error {
	command, err := cleanCommand(command)
	if err != nil {
		return err
	}
	q := &question{take: take, done: make(chan struct{})}
	r, err := i.putQuestion(q, command)
	if err != nil {
		return err
	}
	defer func() {
		i.mu.Lock()
		defer i.mu.Unlock()
		q.over = true
		r.question = nil
	}()
	select {
	case <-q.done:
		return nil
	case <-r.done:
		return conflict("la instancia se apagó")
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (i *Instance) putQuestion(q *question, command string) (*run, error) {
	i.mu.Lock()
	defer i.mu.Unlock()
	if i.run == nil || i.state != StateRunning {
		return nil, conflict("la instancia no está encendida")
	}
	if i.run.question != nil {
		return nil, conflict("ya hay otra pregunta en marcha")
	}
	select {
	case i.run.commands <- command:
	default:
		return nil, conflict("el juego no está atendiendo su consola")
	}
	i.run.question = q
	return i.run, nil
}
