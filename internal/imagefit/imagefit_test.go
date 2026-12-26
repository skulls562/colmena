package imagefit

import (
	"bytes"
	"image"
	"image/png"
	"testing"
)

func TestPNG(t *testing.T) {
	var in bytes.Buffer
	if err := png.Encode(&in, image.NewRGBA(image.Rect(0, 0, 200, 90))); err != nil {
		t.Fatal(err)
	}
	out, err := PNG(in.Bytes(), 64, 64)
	if err != nil {
		t.Fatal(err)
	}
	cfg, err := png.DecodeConfig(bytes.NewReader(out))
	if err != nil || cfg.Width != 64 || cfg.Height != 64 {
		t.Errorf("%+v %v", cfg, err)
	}
	for _, bad := range [][]byte{nil, []byte("<svg/>"), make([]byte, MaxBytes+1)} {
		if _, err := PNG(bad, 64, 64); err == nil {
			t.Errorf("aceptó %d bytes que no son una imagen", len(bad))
		}
	}
}
