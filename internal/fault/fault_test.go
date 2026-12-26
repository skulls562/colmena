package fault

import (
	"errors"
	"fmt"
	"strings"
	"testing"
)

func TestKinds(t *testing.T) {
	for kind, err := range map[Kind]error{
		KindInvalid: Invalid("campo", "a %d", 1), KindNotFound: NotFound("a %d", 1), KindConflict: Conflict("a %d", 1),
		KindForbidden: Forbidden("a %d", 1), KindTooLarge: TooLarge("a %d", 1), KindNoSpace: NoSpace("a %d", 1),
		KindUnavailable: Unavailable("a %d", 1),
	} {
		wrapped := fmt.Errorf("envuelto: %w", err)
		e, ok := As(wrapped)
		if !ok || !Is(wrapped, kind) || e.Error() != "a 1" || Text(wrapped) != "a 1" || (e.Field != "") != (kind == KindInvalid) {
			t.Errorf("%d: %+v", kind, e)
		}
	}
	internal := errors.New(`open C:\secreto`)
	if Is(internal, KindInvalid) || strings.Contains(Text(internal), "secreto") {
		t.Error("un error interno no se enseña")
	}
}

func TestWithCode(t *testing.T) {
	base := Conflict("puerto %d ocupado", 25565)
	params := map[string]string{"port": "25565"}
	coded := WithCode(base, "port.busy", params)
	params["port"] = "mutado"

	orig, _ := As(base)
	got, ok := As(coded)
	if !ok || !Is(coded, KindConflict) || got.Code != "port.busy" || got.Params["port"] != "25565" || got.Message != "puerto 25565 ocupado" {
		t.Fatalf("WithCode: %+v", got)
	}
	if orig.Code != "" || orig.Params != nil {
		t.Errorf("mutó el error original: %+v", orig)
	}
	plain := errors.New("interno")
	if WithCode(plain, "x", nil) != plain {
		t.Error("un error que no es de fault no debe envolverse")
	}
}
