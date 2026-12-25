package main

import "golang.org/x/sys/windows"

// texts son los textos propios de la aplicación; lo demás lo pone el panel.
type texts struct {
	opening, stopping, open, quit, stillHere, askStop string
	noWebView, webViewFailed, noExe, noAnswer         string
	foreign, notStopped, badArgs, alreadyOpen         string
}

var spanish = texts{
	opening:       "Abriendo Colmena…",
	stopping:      "Guardando los mundos y apagando los servidores…",
	open:          "Abrir Colmena",
	quit:          "Salir",
	stillHere:     "Tus servidores siguen encendidos. Colmena queda aquí, junto al reloj.",
	askStop:       "¿Quieres apagar también tus servidores?\n\nSí: se guardan los mundos, se apagan los servidores y se cierra Colmena.\nNo: siguen encendidos y solo se cierra esta ventana.",
	noWebView:     "A este Windows le falta WebView2, el componente de Microsoft con el que Colmena dibuja su ventana.\n\nMientras tanto, Colmena se abre en tu navegador y funciona igual. Para tener la ventana, instala «Microsoft Edge WebView2 Runtime» desde developer.microsoft.com/microsoft-edge/webview2",
	webViewFailed: "La ventana de Colmena no pudo seguir. El panel se abre en tu navegador y funciona igual; tus servidores no se han tocado.\n\nDetalle: %v",
	noExe:         "No se encuentra colmena.exe en:\n%s",
	noAnswer:      "Colmena no respondió en %s.\n\nQuizá ya hay otro Colmena abierto con otro puerto, o la carpeta de datos no se puede usar.",
	foreign:       "En el puerto %d escucha un programa que no es tu Colmena (%s). No se abre: podría ser una página falsa que imite la entrada para quedarse tu contraseña.\n\nSi es el Colmena de otra cuenta de este equipo, o lo abriste como administrador, entra tú en %s.",
	notStopped:    "Colmena todavía está apagando los servidores. No apagues el equipo hasta que termine.",
	badArgs:       "Opciones no válidas: %v",
	alreadyOpen:   "Colmena ya está abierta, pero su ventana no responde.",
}

var english = texts{
	opening:       "Opening Colmena…",
	stopping:      "Saving worlds and stopping the servers…",
	open:          "Open Colmena",
	quit:          "Quit",
	stillHere:     "Your servers are still running. Colmena stays here, next to the clock.",
	askStop:       "Do you also want to stop your servers?\n\nYes: worlds are saved, servers stop and Colmena closes.\nNo: they keep running and only this window closes.",
	noWebView:     "This Windows is missing WebView2, the Microsoft component Colmena uses to draw its window.\n\nMeanwhile, Colmena opens in your browser and works the same. To get the window, install “Microsoft Edge WebView2 Runtime” from developer.microsoft.com/microsoft-edge/webview2",
	webViewFailed: "The Colmena window could not go on. The panel opens in your browser and works the same; your servers were not touched.\n\nDetail: %v",
	noExe:         "colmena.exe was not found at:\n%s",
	noAnswer:      "Colmena did not answer at %s.\n\nMaybe another Colmena is already open on another port, or the data folder cannot be used.",
	foreign:       "A program that is not your Colmena (%[2]s) is listening on port %[1]d. It is not opened: it could be a fake page imitating the sign-in to steal your password.\n\nIf it is the Colmena of another account on this computer, or you opened it as administrator, go to %[3]s yourself.",
	notStopped:    "Colmena is still stopping the servers. Do not turn off the computer until it finishes.",
	badArgs:       "Invalid options: %v",
	alreadyOpen:   "Colmena is already open, but its window does not respond.",
}

const langSpanish = 0x0a // LANG_SPANISH, el idioma principal sin el país

func pickTexts() texts {
	id, _, _ := windows.NewLazySystemDLL("kernel32.dll").NewProc("GetUserDefaultUILanguage").Call()
	if id&0x3ff == langSpanish {
		return spanish
	}
	return english
}
