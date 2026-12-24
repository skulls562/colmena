import { api } from './api';
import { isActive, upsertTask } from './tasks';
import type { ConnectionStatus, ConsoleConnection, Task } from './types';

type Listener = (task: Task) => void;

/**
 * Tareas largas de UNA instancia: carga la lista una vez y recibe el avance por el WebSocket de eventos
 * (`{"type":"task"}`, docs/API.md). Al reconectar vuelve a pedir la lista para no perder nada.
 */
export class TaskWatcher {
	list = $state<Task[]>([]);
	status = $state<ConnectionStatus>('connecting');
	private conn: ConsoleConnection | null = null;
	private finished = new Set<Listener>();
	private dead = false;

	constructor(readonly id: string) {
		this.conn = api.openConsole(id, {
			onMessage: (m) => {
				if (m.type === 'task') this.apply(m.task);
			},
			onStatus: (s) => {
				this.status = s;
				if (s === 'open') this.reload();
			}
		});
	}

	async reload() {
		try {
			const fresh = await api.listTasks(this.id);
			if (this.dead) return;
			// Es historia: no se avisa de lo que ya había terminado antes de abrir la página.
			for (const t of fresh) this.apply(t, true);
		} catch {
			// Sin lista seguimos con lo que llegue por el socket.
		}
	}

	/** Actualiza una tarea; si acaba de terminar, avisa a quien la espera. */
	apply(task: Task, history = false) {
		const prev = this.list.find((t) => t.id === task.id);
		// El aviso del WebSocket puede llegar antes que la respuesta de la petición que creó la tarea: lo terminado no vuelve atrás.
		if (prev && !isActive(prev) && isActive(task)) return;
		this.list = upsertTask(this.list, task);
		if (!history && !isActive(task) && (!prev || isActive(prev))) for (const f of this.finished) f(task);
	}

	/** Registra una función que se llama cada vez que una tarea termina (bien, mal o cancelada). */
	onFinished(f: Listener): () => void {
		this.finished.add(f);
		return () => this.finished.delete(f);
	}

	get active(): Task[] {
		return this.list.filter(isActive);
	}

	/** Quita de la vista una tarea ya terminada (solo local). */
	dismiss(id: string) {
		this.list = this.list.filter((t) => t.id !== id || isActive(t));
	}

	destroy() {
		this.dead = true;
		this.conn?.close();
		this.finished.clear();
	}
}
