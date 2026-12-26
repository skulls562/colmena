package api

import (
	"bytes"
	"image"
	"image/png"
	"testing"
)

func TestCoverUploadAndRemove(t *testing.T) {
	h := setup(t, "")
	h.api.DataDir = t.TempDir()
	adm := h.admin()
	path := "/api/instances/" + adm.instance() + "/cover"
	var img bytes.Buffer
	if err := png.Encode(&img, image.NewRGBA(image.Rect(0, 0, 100, 100))); err != nil {
		t.Fatal(err)
	}
	adm.want(404, "GET", path, "")
	adm.want(400, "PUT", path, "<svg/>")
	adm.want(204, "PUT", path, img.String())
	r := adm.want(200, "GET", path, "")
	if cfg, err := png.DecodeConfig(bytes.NewReader([]byte(r.body))); err != nil || cfg.Width != coverWidth || cfg.Height != coverHeight {
		t.Errorf("%+v %v", cfg, err)
	}
	adm.want(204, "DELETE", path, "")
	adm.want(404, "GET", path, "")
}
