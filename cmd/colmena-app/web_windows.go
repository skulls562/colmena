package main

import (
	"errors"
	"syscall"
	"time"
	"unsafe"

	"github.com/wailsapp/go-webview2/pkg/edge"
	"golang.org/x/sys/windows"
)

// La biblioteca no trae los avisos de navegación, así que se piden aquí por su lugar en la interfaz COM, que Microsoft no
// cambia nunca (WebView2.h).
const (
	methodAddNavigationStarting      = 7  // ICoreWebView2
	methodAddFrameNavigationStarting = 17 // ICoreWebView2
	methodAddNewWindowRequested      = 44 // ICoreWebView2
	methodClose                      = 24 // ICoreWebView2Controller

	argsURI              = 3
	navPutCancel         = 8 // ICoreWebView2NavigationStartingEventArgs
	navUserInitiated     = 4
	newPutHandled        = 6 // ICoreWebView2NewWindowRequestedEventArgs
	newUserInitiated     = 8
	noInterface          = 0x80004002
	freshStart           = 10 * time.Second
	processBrowserExited = 0
)

// comObject es cualquier objeto COM: lo primero es siempre su tabla de métodos.
type comObject struct{ methods *[64]uintptr }

func (o *comObject) call(method int, args ...uintptr) error {
	hr, _, _ := syscall.SyscallN(o.methods[method], append([]uintptr{uintptr(unsafe.Pointer(o))}, args...)...)
	if int32(hr) < 0 {
		return syscall.Errno(hr)
	}
	return nil
}

func (o *comObject) text(method int) (string, error) {
	var out *uint16
	if err := o.call(method, uintptr(unsafe.Pointer(&out))); err != nil {
		return "", err
	}
	defer windows.CoTaskMemFree(unsafe.Pointer(out))
	return windows.UTF16PtrToString(out), nil
}

func (o *comObject) flag(method int) bool {
	var out int32
	return o.call(method, uintptr(unsafe.Pointer(&out))) == nil && out != 0
}

// handler es un aviso COM hecho en Go.
type handler struct {
	methods *[4]uintptr
	fn      func(args *comObject)
}

var handlerMethods = [4]uintptr{
	windows.NewCallback(func(_ *handler, _ uintptr, out *uintptr) uintptr { *out = 0; return noInterface }),
	windows.NewCallback(func(*handler) uintptr { return 1 }), // vive lo que la aplicación
	windows.NewCallback(func(*handler) uintptr { return 1 }),
	windows.NewCallback(func(h *handler, _ uintptr, args *comObject) uintptr { h.fn(args); return 0 }),
}

// web es la página de dentro de la ventana.
type web struct {
	*edge.Chromium
	view  *comObject
	panel string
	keep  []*handler // para que el recolector no se los lleve
}

// openWeb pone la página en la ventana. fail se llama si no puede seguir; después de fail, el programa termina.
func openWeb(window windows.HWND, data, panel string, dark bool, fail func(error)) (*web, error) {
	w := &web{Chromium: edge.NewChromium(), panel: panel}
	w.DataPath = data
	w.AdditionalBrowserArgs = browserArgs
	w.SetErrorCallback(fail)
	w.SetGlobalPermission(edge.CoreWebView2PermissionStateDeny) // ni cámara, ni micrófono, ni ubicación
	w.ProcessFailedCallback = w.crashed(time.Now(), fail)
	w.Embed(uintptr(window))
	core, err := w.GetController().GetCoreWebView2()
	if err != nil {
		return nil, err
	}
	w.view = (*comObject)(unsafe.Pointer(core))
	if err := errors.Join(w.guard(), w.settle()); err != nil {
		return nil, err // sin los límites puestos no se abre nada
	}
	w.Init(pageScript)
	if dark {
		w.SetBackgroundColour(0x1a, 0x19, 0x18, 255)
	} else {
		w.SetBackgroundColour(0xdc, 0xdb, 0xd7, 255)
	}
	w.Resize()
	return w, nil
}

// settle quita lo que un panel no necesita: es un programa, no un navegador. Los atajos de editar (copiar, pegar,
// seleccionar, deshacer) no son de los que se quitan.
func (w *web) settle() error {
	set, err := w.GetSettings()
	if err != nil {
		return err
	}
	if c := w.GetController().GetICoreWebView2Controller3(); c != nil {
		_ = c.PutShouldDetectMonitorScaleChanges(true) // solo afecta a la nitidez al cambiar de pantalla
	}
	_ = w.PutIsPasswordAutosaveEnabled(true) // pregunta antes de guardar, como cualquier navegador
	return errors.Join(set.PutAreDevToolsEnabled(false), set.PutAreHostObjectsAllowed(false), set.PutIsWebMessageEnabled(false),
		set.PutIsStatusBarEnabled(false),
		// Con los de GetSettings y no con los de GetICoreWebView2Settings5/6: en la biblioteca esos mandan «sí» aunque se pida «no».
		set.PutIsZoomControlEnabled(false), set.PutIsPinchZoomEnabled(false), set.PutIsSwipeNavigationEnabled(false),
		set.PutAreBrowserAcceleratorKeysEnabled(false))
}

// guard no deja salir del panel: lo de fuera se abre en el navegador, y solo si la persona pulsó algo.
func (w *web) guard() error {
	starting := func(top bool) func(args *comObject) {
		return func(args *comObject) {
			target, err := args.text(argsURI)
			where := judge(w.panel, target)
			if err == nil && where == allow {
				return
			}
			_ = args.call(navPutCancel, 1)
			if err == nil && where == outside && (args.flag(navUserInitiated) || (top && isGoogleStep(w.panel, target))) {
				openOutside(target)
			}
		}
	}
	return errors.Join(
		w.listen(methodAddNavigationStarting, starting(true)),
		w.listen(methodAddFrameNavigationStarting, starting(false)),
		w.listen(methodAddNewWindowRequested, func(args *comObject) {
			_ = args.call(newPutHandled, 1) // nunca otra ventana
			target, err := args.text(argsURI)
			if err != nil || !args.flag(newUserInitiated) {
				return
			}
			switch judge(w.panel, target) {
			case allow:
				w.Navigate(target)
			case outside:
				openOutside(target)
			}
		}),
	)
}

func (w *web) listen(method int, fn func(*comObject)) error {
	h := &handler{methods: &handlerMethods, fn: fn}
	w.keep = append(w.keep, h)
	var token int64
	return w.view.call(method, uintptr(unsafe.Pointer(h)), uintptr(unsafe.Pointer(&token)))
}

// crashed vuelve a cargar la página si se cayó; si se cayó el propio navegador, o vuelve a caer enseguida, se rinde.
func (w *web) crashed(last time.Time, fail func(error)) func(*edge.ICoreWebView2, *edge.ICoreWebView2ProcessFailedEventArgs) {
	return func(_ *edge.ICoreWebView2, args *edge.ICoreWebView2ProcessFailedEventArgs) {
		kind, err := args.GetProcessFailedKind()
		if err == nil && kind > 2 {
			return // procesos auxiliares: los repone solo
		}
		if err != nil || kind == processBrowserExited || time.Since(last) < freshStart {
			fail(errors.New("WebView2 se cerró de golpe"))
			return
		}
		last = time.Now()
		w.Navigate(w.panel)
	}
}

// focus lleva el teclado a la página. Con la ventana oculta o minimizada no puede, y no importa.
func (w *web) focus() {
	_ = w.GetController().MoveFocus(edge.COREWEBVIEW2_MOVE_FOCUS_REASON_PROGRAMMATIC)
}

// close la cierra en orden: así guarda la sesión del panel.
func (w *web) close() {
	w.ShuttingDown()
	_ = (*comObject)(unsafe.Pointer(w.GetController())).call(methodClose)
}
