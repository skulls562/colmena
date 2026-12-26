package main

import (
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

var (
	kernel32 = windows.NewLazySystemDLL("kernel32.dll")
	user32   = windows.NewLazySystemDLL("user32.dll")
	gdi32    = windows.NewLazySystemDLL("gdi32.dll")
	shell32  = windows.NewLazySystemDLL("shell32.dll")

	registerClass      = user32.NewProc("RegisterClassExW")
	createWindow       = user32.NewProc("CreateWindowExW")
	defWindow          = user32.NewProc("DefWindowProcW")
	showWindow         = user32.NewProc("ShowWindow")
	isIconic           = user32.NewProc("IsIconic")
	setForeground      = user32.NewProc("SetForegroundWindow")
	allowForeground    = user32.NewProc("AllowSetForegroundWindow")
	getMessage         = user32.NewProc("GetMessageW")
	translateMessage   = user32.NewProc("TranslateMessage")
	dispatchMessage    = user32.NewProc("DispatchMessageW")
	postMessage        = user32.NewProc("PostMessageW")
	sendMessageTimeout = user32.NewProc("SendMessageTimeoutW")
	registerMessage    = user32.NewProc("RegisterWindowMessageW")
	findWindowEx       = user32.NewProc("FindWindowExW")
	getWindowPID       = user32.NewProc("GetWindowThreadProcessId")
	loadImage          = user32.NewProc("LoadImageW")
	loadCursor         = user32.NewProc("LoadCursorW")
	getSystemMetrics   = user32.NewProc("GetSystemMetrics")
	getDPI             = user32.NewProc("GetDpiForWindow")
	getSystemDPI       = user32.NewProc("GetDpiForSystem")
	setWindowPos       = user32.NewProc("SetWindowPos")
	beginPaint         = user32.NewProc("BeginPaint")
	endPaint           = user32.NewProc("EndPaint")
	fillRect           = user32.NewProc("FillRect")
	drawText           = user32.NewProc("DrawTextW")
	getClientRect      = user32.NewProc("GetClientRect")
	invalidate         = user32.NewProc("InvalidateRect")
	createMenu         = user32.NewProc("CreatePopupMenu")
	appendMenu         = user32.NewProc("AppendMenuW")
	trackMenu          = user32.NewProc("TrackPopupMenu")
	destroyMenu        = user32.NewProc("DestroyMenu")
	setDefaultItem     = user32.NewProc("SetMenuDefaultItem")
	getCursorPos       = user32.NewProc("GetCursorPos")
	createBrush        = gdi32.NewProc("CreateSolidBrush")
	createFont         = gdi32.NewProc("CreateFontW")
	selectObject       = gdi32.NewProc("SelectObject")
	deleteObject       = gdi32.NewProc("DeleteObject")
	setTextColor       = gdi32.NewProc("SetTextColor")
	setBkMode          = gdi32.NewProc("SetBkMode")
	notifyIcon         = shell32.NewProc("Shell_NotifyIconW")
	setAppID           = shell32.NewProc("SetCurrentProcessExplicitAppUserModelID")
	getModuleHandle    = kernel32.NewProc("GetModuleHandleW")
)

const (
	// Los del lienzo y el texto del panel (web/src/app.css), en el orden de Windows: azul, verde, rojo.
	darkBack, darkText   = 0x0018191a, 0x00f3f4f5
	lightBack, lightText = 0x00d7dbdc, 0x00161718

	personalizeColors = `Software\Microsoft\Windows\CurrentVersion\Themes\Personalize`

	wmSize, wmActivate, wmPaint, wmClose, wmQueryEnd, wmEnd = 0x05, 0x06, 0x0f, 0x10, 0x11, 0x16
	wmEraseBackground, wmGetMinMax, wmCommand, wmMoving     = 0x14, 0x24, 0x111, 0x216
	wmMove, wmDPIChanged, wmContextMenu                     = 0x03, 0x2e0, 0x7b
	wmLeftUp, wmRightUp, wmApp                              = 0x202, 0x205, 0x8000
	wmSettingChange                                         = 0x1a

	swHide, swShow, swRestore = 0, 5, 9
)

type point struct{ X, Y int32 }

type rect struct{ Left, Top, Right, Bottom int32 }

type message struct {
	Window         windows.HWND
	Message        uint32
	WParam, LParam uintptr
	Time           uint32
	Point          point
}

type windowClass struct {
	Size, Style                        uint32
	Proc                               uintptr
	ClassExtra, WindowExtra            int32
	Instance, Icon, Cursor, Background uintptr
	Menu, Name                         *uint16
	IconSmall                          uintptr
}

type paintInfo struct {
	DC              uintptr
	Erase           int32
	Paint           rect
	Restore, Update int32
	Reserved        [32]byte
}

type minMax struct{ Reserved, MaxSize, MaxPosition, MinTrack, MaxTrack point }

// notifyData es NOTIFYICONDATAW: el icono de junto al reloj.
type notifyData struct {
	Size                       uint32
	Window                     windows.HWND
	ID, Flags, CallbackMessage uint32
	Icon                       uintptr
	Tip                        [128]uint16
	State, StateMask           uint32
	Info                       [256]uint16
	Version                    uint32
	InfoTitle                  [64]uint16
	InfoFlags                  uint32
	GUID                       windows.GUID
	BalloonIcon                uintptr
}

// wide pasa un texto a lo que espera Windows. Los textos son de la aplicación y nunca llevan un cero dentro.
func wide(s string) *uint16 {
	p, err := windows.UTF16PtrFromString(s)
	if err != nil {
		p = new(uint16)
	}
	return p
}

func ptr[T any](p *T) uintptr { return uintptr(unsafe.Pointer(p)) }

func say(window windows.HWND, text string, style uint32) int32 {
	answer, _ := windows.MessageBox(window, wide(text), wide("Colmena"), style|windows.MB_SETFOREGROUND)
	return answer
}

// openOutside abre una dirección http o https, ya comprobada, en el navegador de siempre.
func openOutside(address string) {
	_ = windows.ShellExecute(0, wide("open"), wide(address), nil, nil, windows.SW_SHOWNORMAL)
}

func prefersDark() bool {
	k, err := registry.OpenKey(registry.CURRENT_USER, personalizeColors, registry.QUERY_VALUE)
	if err != nil {
		return true
	}
	defer k.Close()
	light, _, err := k.GetIntegerValue("AppsUseLightTheme")
	return err != nil || light == 0
}
