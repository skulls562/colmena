// Package imagefit recorta y reescala las imágenes que sube una persona. Siempre sale un PNG nuevo:
// del archivo original solo se aprovechan los píxeles.
package imagefit

import (
	"bytes"
	"image"
	"image/color"
	"image/draw"
	_ "image/gif"  // formatos admitidos
	_ "image/jpeg" // formatos admitidos
	"image/png"

	"github.com/skulls562/colmena/internal/fault"
)

const (
	// MaxBytes es lo más que puede pesar una imagen subida.
	MaxBytes = 5 << 20
	maxSide  = 4096
)

// PNG recorta el centro de data a la proporción width×height y lo deja de ese tamaño.
func PNG(data []byte, width, height int) ([]byte, error) {
	bad := fault.Invalid("file", "sube una imagen PNG, JPG o GIF de hasta %d MB y %d píxeles de lado", MaxBytes>>20, maxSide)
	if len(data) > MaxBytes {
		return nil, bad
	}
	cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || cfg.Width < 1 || cfg.Height < 1 || cfg.Width > maxSide || cfg.Height > maxSide {
		return nil, bad
	}
	img, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, bad
	}
	b := img.Bounds()
	src := image.NewRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
	draw.Draw(src, src.Bounds(), img, b.Min, draw.Src)
	cw, ch := b.Dx(), b.Dx()*height/width
	if ch > b.Dy() {
		cw, ch = b.Dy()*width/height, b.Dy()
	}
	cw, ch = max(cw, 1), max(ch, 1)
	x0, y0 := (b.Dx()-cw)/2, (b.Dy()-ch)/2
	out := image.NewRGBA(image.Rect(0, 0, width, height))
	// Cada píxel de salida es la media de los que caen en él; al ampliar, el más cercano.
	for y := range height {
		top := y0 + y*ch/height
		bottom := max(y0+(y+1)*ch/height, top+1)
		for x := range width {
			left := x0 + x*cw/width
			right := max(x0+(x+1)*cw/width, left+1)
			var r, g, bl, a, n uint64
			for sy := top; sy < bottom; sy++ {
				for sx := left; sx < right; sx++ {
					c := src.RGBAAt(sx, sy)
					r, g, bl, a, n = r+uint64(c.R), g+uint64(c.G), bl+uint64(c.B), a+uint64(c.A), n+1
				}
			}
			out.SetRGBA(x, y, color.RGBA{uint8(r / n), uint8(g / n), uint8(bl / n), uint8(a / n)}) //nolint:gosec // medias de bytes
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, out); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}
