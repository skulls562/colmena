package loan

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/skulls562/colmena/internal/fault"
	"github.com/skulls562/colmena/internal/files"
	"github.com/skulls562/colmena/internal/instance"
	"github.com/skulls562/colmena/internal/task"
)

// Una carta pequeña no puede pedir cientos de veces su tamaño en memoria ni millones de carpetas.
func TestLettersCannotAskForTooMuch(t *testing.T) {
	l := letter{Kind: kindLoan, Loan: task.NewID() + task.NewID(), Server: instance.Portable{Template: "x"}, Files: map[string]sentFile{}}
	for i := range 2 * maxFiles / 200 {
		l.Files[fmt.Sprintf("%d", i)+strings.Repeat("/a", 210)] = sentFile{SHA256: sumOf(nil)}
	}
	if l.check() == nil {
		t.Errorf("%d archivos en más de %d carpetas", len(l.Files), 2*maxFiles)
	}

	luis, mala := stranger(t)
	s := mala.forges(luis, kindLoan, task.NewID()+task.NewID(), "mundo")
	s.base.Server.Variables = map[string]any{"x": make([][0]int, maxParts)}
	_, err := luis.gets(s.parcel(map[string]string{"world/level.dat": "nivel"}))
	luis.wantCode(err, "loan.does_not_match")
}

// La carta de un servidor enorme pero normal cabe.
func TestBigLettersFit(t *testing.T) {
	l := letter{Kind: kindLoan, Loan: task.NewID() + task.NewID(), Server: instance.Portable{Template: "x"}, Files: map[string]sentFile{}}
	for i := range maxFiles {
		l.Dirs = append(l.Dirs, fmt.Sprintf("mundo/%d", i))
		l.Files[fmt.Sprintf(`mundo/%d/{a,b;[c].dat`, i)] = sentFile{SHA256: sumOf(nil)}
	}
	must(t, l.check())
	text, err := json.Marshal(l)
	must(t, err)
	if n := parts(text); n > maxParts {
		t.Errorf("%d piezas", n)
	}
}

// Los servidores pueden estar en otro disco: que quepa donde llega no dice que quepa allí.
func TestRoomWhereTheServerGoes(t *testing.T) {
	luis, mala := stranger(t)
	full := fault.NoSpace("lleno")
	room = func(dir string, need, margin int64) error {
		if strings.Contains(dir, "instances") {
			return full
		}
		return files.Room(dir, need, margin)
	}
	defer func() { room = files.Room }()
	_, err := luis.gets(mala.forges(luis, kindLoan, task.NewID()+task.NewID(), "mundo").parcel(map[string]string{"world/level.dat": "nivel"}))
	if !errors.Is(err, full) || len(luis.Manager.IDs()) != 0 {
		t.Errorf("%v %v", err, luis.Manager.IDs())
	}
}
