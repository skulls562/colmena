package backup

import (
	"encoding/json"
	"testing"
)

func TestCopierWarningCodesStayAligned(t *testing.T) {
	c := &copier{}
	c.warn("aviso sin clave")
	c.warnCoded("se copió encendido", "backup.warn.hot_no_hook", nil)
	c.skip("world/session.lock", "el juego lo tiene bloqueado y no se copió", "backup.warn.skip_locked")

	if len(c.warnings) != 3 || len(c.warningCodes) != 3 {
		t.Fatalf("longitudes: warnings=%d codes=%d", len(c.warnings), len(c.warningCodes))
	}
	if c.warningCodes[0].Code != "" {
		t.Errorf("warn plano no debe tener clave: %+v", c.warningCodes[0])
	}
	if c.warningCodes[1].Code != "backup.warn.hot_no_hook" {
		t.Errorf("warnCoded: %+v", c.warningCodes[1])
	}
	if c.warningCodes[2].Code != "backup.warn.skip_locked" || c.warningCodes[2].Params["path"] != "world/session.lock" {
		t.Errorf("skip: %+v", c.warningCodes[2])
	}
	raw, err := json.Marshal(Backup{ID: "b1", Warnings: c.warnings, WarningCodes: c.warningCodes, ErrorCode: "backup.err.interrupted"})
	if err != nil {
		t.Fatal(err)
	}
	var got Backup
	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatal(err)
	}
	if got.ErrorCode != "backup.err.interrupted" || len(got.WarningCodes) != 3 || got.WarningCodes[2].Params["path"] != "world/session.lock" {
		t.Errorf("roundtrip JSON: %+v", got)
	}
}
