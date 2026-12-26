package main

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"
)

const (
	msgTray  = wmApp + 1 // el icono de junto al reloj
	msgReady = wmApp + 2 // Colmena contesta, o no se pudo
	msgShow  = wmApp + 3 // la persona volvió a abrir la aplicación
	msgQuit  = wmApp + 4 // salir sin preguntar («--quit»)
	msgDone  = wmApp + 5 // Colmena terminó de apagarse

	itemOpen, itemQuit  = 1, 2
	answerYes, answerNo = 6, 7 // IDYES, IDNO

	width, height       = 1280, 820
	minWidth, minHeight = 380, 480
	defaultDPI          = 96
	iconID              = 1
)

// ui es la ventana, con su icono junto al reloj. Todo pasa en su hilo; lo lento va aparte y avisa con un mensaje.
type ui struct {
	server  *server
	self    string
	profile string // lo que guarda WebView2
	say     texts
	dark    bool

	window   windows.HWND
	web      *web
	icon     uintptr
	token    uintptr
	panel    string
	failure  error
	status   string
	busy     bool // hay algo lento en marcha
	asking   bool // el diálogo de salida está abierto
	stopping bool // ya se está apagando Colmena
	wantStop bool // pidieron apagar mientras conectaba
	hinted   bool
	redraw   uint32 // el Explorador se reinició: hay que volver a poner el icono
}

// open crea la ventana y ya la enseña, con «Abriendo…».
func (u *ui) open(class string) error {
	tok, err := writeWindowToken(u.profile)
	if err != nil {
		return err
	}
	u.token = tok
	instance, _, _ := getModuleHandle.Call(0)
	const image, shared = 1, 0x8000 // IMAGE_ICON, LR_SHARED
	big, _, _ := loadImage.Call(instance, iconID, image, 0, 0, shared|0x40)
	small, _, _ := getSystemMetrics.Call(49) // SM_CXSMICON
	u.icon, _, _ = loadImage.Call(instance, iconID, image, small, small, shared)
	cursor, _, _ := loadCursor.Call(0, 32512) // IDC_ARROW
	wc := windowClass{Proc: windows.NewCallback(u.handle), Instance: instance, Icon: big, IconSmall: u.icon, Cursor: cursor, Name: wide(class)}
	wc.Size = uint32(unsafe.Sizeof(wc))
	if ok, _, err := registerClass.Call(ptr(&wc)); ok == 0 {
		return fmt.Errorf("RegisterClassEx: %w", err)
	}
	dpi, _, _ := getSystemDPI.Call()
	scale := func(n int) uintptr { return uintptr(n) * dpi / defaultDPI }
	screenW, _, _ := getSystemMetrics.Call(16) // SM_CXFULLSCREEN: sin la barra de tareas
	screenH, _, _ := getSystemMetrics.Call(17)
	w, h := min(scale(width), screenW), min(scale(height), screenH)
	const overlapped, clipChildren = 0x00cf0000, 0x02000000
	hwnd, _, err := createWindow.Call(0, ptr(wide(class)), ptr(wide("Colmena")), overlapped|clipChildren, (screenW-w)/2, (screenH-h)/2, w, h, 0, 0, instance, 0)
	if hwnd == 0 {
		return fmt.Errorf("CreateWindowEx: %w", err)
	}
	u.window = windows.HWND(hwnd)
	u.paintFrame()
	created, _, _ := registerMessage.Call(ptr(wide("TaskbarCreated")))
	u.redraw = uint32(created)
	u.tray(0, "") // NIM_ADD
	u.show()
	return nil
}

func (u *ui) paintFrame() {
	on, color := uint32(0), uint32(0xffffffff) // claro: el color de Windows
	if u.dark {
		on, color = 1, darkBack
	}
	for attr, value := range map[uint32]*uint32{20: &on, 35: &color} { // modo oscuro y color de la barra; en un Windows viejo no hace nada
		_ = windows.DwmSetWindowAttribute(u.window, attr, unsafe.Pointer(value), 4)
	}
}

// show enseña la ventana y se asegura de que Colmena sigue en marcha.
func (u *ui) show() {
	how := swShow
	if iconic, _, _ := isIconic.Call(uintptr(u.window)); iconic != 0 {
		how = swRestore
	}
	showWindow.Call(uintptr(u.window), uintptr(how))
	setForeground.Call(uintptr(u.window))
	if u.stopping || u.wantStop {
		return
	}
	if u.web != nil {
		_ = u.web.Show()
		u.web.focus()
	}
	u.connect()
}

func (u *ui) hide() {
	showWindow.Call(uintptr(u.window), swHide)
	if u.web != nil {
		_ = u.web.Hide() // sin ventana no gasta
	}
	if !u.hinted {
		u.hinted = true
		u.tray(1, u.say.stillHere)
	}
}

func (u *ui) connect() {
	if u.busy {
		return
	}
	u.busy = true
	if u.web == nil {
		u.write(u.say.opening)
	}
	go func() {
		panel, err := u.server.ensure()
		u.panel, u.failure = panel, err // los lee la ventana solo después del mensaje
		u.post(msgReady)
	}()
}

// ready pone el panel en la ventana cuando Colmena contesta.
func (u *ui) ready() {
	u.busy = false
	if u.wantStop {
		u.wantStop = false
		u.shutdown()
		return
	}
	if u.failure != nil {
		say(u.window, u.failure.Error(), windows.MB_ICONERROR)
		u.exit(1)
	}
	if u.web != nil && u.web.panel == u.panel {
		return
	}
	if u.web != nil { // Colmena volvió con otra dirección (con o sin HTTPS)
		u.web.panel = u.panel
		u.web.Navigate(u.start())
		return
	}
	w, err := openWeb(u.window, u.profile, u.panel, u.dark, u.surrender)
	if err != nil {
		u.surrender(err)
		return
	}
	u.web = w
	w.Navigate(u.start())
	w.focus()
}

// start es la primera página. La primera vez es la de crear el administrador, con el código que Colmena dejó en su carpeta,
// que solo esta cuenta puede leer. Va tras «#»: no sale de la ventana ni queda en ningún registro.
func (u *ui) start() string {
	code, err := os.ReadFile(filepath.Join(filepath.Dir(u.profile), setupCodeFile))
	if err != nil {
		return u.panel
	}
	return u.panel + "/setup#codigo=" + url.QueryEscape(strings.TrimSpace(string(code)))
}

// surrender deja el panel en el navegador si la ventana no puede seguir.
func (u *ui) surrender(err error) {
	u.tray(2, "")
	openOutside(u.panel)
	say(0, fmt.Sprintf(u.say.webViewFailed, err), windows.MB_ICONWARNING)
	os.Exit(1)
}

func (u *ui) askQuit() {
	if u.asking || u.stopping {
		return
	}
	u.asking = true
	answer := say(u.window, u.say.askStop, windows.MB_YESNOCANCEL|windows.MB_ICONQUESTION|windows.MB_DEFBUTTON2)
	u.asking = false
	switch answer {
	case answerNo:
		u.exit(0)
	case answerYes:
		u.shutdown()
	}
}

// shutdown apaga Colmena con sus servidores y se cierra al terminar.
func (u *ui) shutdown() {
	if u.stopping {
		return
	}
	if u.web != nil {
		_ = u.web.Hide()
	}
	showWindow.Call(uintptr(u.window), swShow)
	u.write(u.say.stopping)
	if u.busy {
		u.wantStop = true
		return
	}
	u.stopping = true
	u.busy = true
	go func() {
		if u.server.installed() {
			u.failure = u.server.stop(context.Background())
		} else {
			u.failure = nil
		}
		u.post(msgDone)
	}()
}

func (u *ui) done() {
	if errors.Is(u.failure, errNotStopped) {
		say(u.window, u.say.notStopped, windows.MB_ICONWARNING)
	} else if u.failure != nil {
		say(u.window, u.failure.Error(), windows.MB_ICONERROR)
	}
	u.exit(0)
}

func (u *ui) exit(code int) {
	u.tray(2, "") // NIM_DELETE
	_ = os.Remove(filepath.Join(u.profile, tokenFile))
	if u.web != nil {
		u.web.close()
	}
	os.Exit(code)
}

func (u *ui) fromPeer(w, l uintptr) bool {
	pid := uint32(w)
	if u.token == 0 || l != u.token || pid == 0 || pid == windows.GetCurrentProcessId() {
		return false
	}
	_, ok := sameProgram(pid, u.self)
	return ok
}

func (u *ui) post(msg uint32) { postMessage.Call(uintptr(u.window), uintptr(msg), 0, 0) }

func (u *ui) write(text string) {
	u.status = text
	invalidate.Call(uintptr(u.window), 0, 1)
}

// handle atiende los mensajes de la ventana.
func (u *ui) handle(window windows.HWND, msg uint32, w, l uintptr) uintptr {
	switch msg {
	case msgReady:
		u.ready()
	case msgDone:
		u.done()
	case msgShow:
		if u.fromPeer(w, l) {
			u.show()
		}
	case msgQuit:
		if u.fromPeer(w, l) {
			u.exit(0)
		}
	case msgTray:
		u.trayEvent(uint32(l) & 0xffff)
	case wmSettingChange: // la persona cambió el tema de Windows
		if dark := prefersDark(); dark != u.dark {
			u.dark = dark
			u.paintFrame()
			invalidate.Call(uintptr(window), 0, 1)
		}
	case wmClose:
		u.hide()
	case wmEnd:
		if w != 0 { // Windows se apaga, o un instalador va a cambiar el programa
			u.exit(0)
		}
	case wmSize, wmMove, wmMoving:
		if u.web != nil {
			if msg == wmSize {
				u.web.Resize()
			}
			_ = u.web.NotifyParentWindowPositionChanged()
		}
	case wmActivate:
		if u.web != nil && w&0xffff != 0 {
			u.web.focus()
		}
	case wmDPIChanged:
		r := (*rect)(fromWindows(l))
		setWindowPos.Call(uintptr(window), 0, uintptr(r.Left), uintptr(r.Top), uintptr(r.Right-r.Left), uintptr(r.Bottom-r.Top), 0x14)
	case wmGetMinMax:
		dpi, _, _ := getDPI.Call(uintptr(window))
		(*minMax)(fromWindows(l)).MinTrack = point{int32(minWidth * dpi / defaultDPI), int32(minHeight * dpi / defaultDPI)}
	case wmEraseBackground:
		return 1
	case wmPaint:
		u.paint()
	default:
		if msg != 0 && msg == u.redraw {
			u.tray(0, "")
			return 0
		}
		r, _, _ := defWindow.Call(uintptr(window), uintptr(msg), w, l)
		return r
	}
	return 0
}

// fromWindows lee un puntero que llega dentro de un mensaje: es memoria de Windows, no de Go.
func fromWindows(l uintptr) unsafe.Pointer { return *(*unsafe.Pointer)(unsafe.Pointer(&l)) }

func (u *ui) paint() {
	var info paintInfo
	dc, _, _ := beginPaint.Call(uintptr(u.window), ptr(&info))
	defer endPaint.Call(uintptr(u.window), ptr(&info))
	var area rect
	getClientRect.Call(uintptr(u.window), ptr(&area))
	back, ink := lightBack, lightText
	if u.dark {
		back, ink = darkBack, darkText
	}
	brush, _, _ := createBrush.Call(uintptr(back))
	defer deleteObject.Call(brush)
	fillRect.Call(dc, ptr(&area), brush)
	dpi, _, _ := getDPI.Call(uintptr(u.window))
	const clearType = 5
	font, _, _ := createFont.Call(20*dpi/defaultDPI, 0, 0, 0, 400, 0, 0, 0, 1, 0, 0, clearType, 0, ptr(wide("Segoe UI")))
	defer deleteObject.Call(font)
	old, _, _ := selectObject.Call(dc, font)
	defer selectObject.Call(dc, old)
	setTextColor.Call(dc, uintptr(ink))
	setBkMode.Call(dc, 1)
	const middle = 0x25 // centrado, en una línea
	drawText.Call(dc, ptr(wide(u.status)), ^uintptr(0), ptr(&area), middle)
}

// tray pone (0), cambia (1) o quita (2) el icono de junto al reloj; con texto, enseña un aviso.
func (u *ui) tray(action uint32, text string) {
	data := notifyData{Window: u.window, ID: 1, Flags: 0x7, CallbackMessage: msgTray, Icon: u.icon}
	data.Size = uint32(unsafe.Sizeof(data))
	copy(data.Tip[:len(data.Tip)-1], windows.StringToUTF16("Colmena"))
	if text != "" {
		data.Flags |= 0x10 // NIF_INFO
		copy(data.InfoTitle[:len(data.InfoTitle)-1], windows.StringToUTF16("Colmena"))
		copy(data.Info[:len(data.Info)-1], windows.StringToUTF16(text))
	}
	notifyIcon.Call(uintptr(action), ptr(&data))
}

func (u *ui) trayEvent(event uint32) {
	switch event {
	case wmLeftUp:
		u.show()
	case wmRightUp, wmContextMenu:
		if u.asking || u.stopping {
			return
		}
		menu, _, _ := createMenu.Call()
		defer destroyMenu.Call(menu)
		appendMenu.Call(menu, 0, itemOpen, ptr(wide(u.say.open)))
		appendMenu.Call(menu, 0, itemQuit, ptr(wide(u.say.quit)))
		setDefaultItem.Call(menu, itemOpen, 0)
		var at point
		getCursorPos.Call(ptr(&at))
		setForeground.Call(uintptr(u.window)) // sin esto el menú no se cierra al pulsar fuera
		const returnChoice = 0x100
		choice, _, _ := trackMenu.Call(menu, returnChoice, uintptr(at.X), uintptr(at.Y), 0, uintptr(u.window), 0)
		switch choice {
		case itemOpen:
			u.show()
		case itemQuit:
			u.askQuit()
		}
	}
}

// loop atiende la ventana hasta que se sale.
func (u *ui) loop() {
	var m message
	for {
		if r, _, _ := getMessage.Call(ptr(&m), 0, 0, 0); int32(r) <= 0 {
			u.exit(0)
		}
		translateMessage.Call(ptr(&m))
		dispatchMessage.Call(ptr(&m))
	}
}
