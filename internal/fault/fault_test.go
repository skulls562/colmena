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
