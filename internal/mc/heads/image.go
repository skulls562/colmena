package heads

import (
	"bytes"
	"errors"
	"image"
	"image/color"
	"image/draw"
	"image/png"
)

const (
	skinWidth = 64
	faceSide  = 8
	scale     = 8 // la cabeza sale de 64×64
)

// Dónde están en la skin la cara y la capa del sombrero.
var (
	faceAt = image.Pt(8, 8)
	hatAt  = image.Pt(40, 8)
)

// compose saca la cabeza de una skin: la cara, el sombrero encima y ampliada sin suavizar. Las medidas se miran antes
// de decodificar.
func compose(data []byte) ([]byte, error) {
	if len(data) > maxSkin {
		return nil, errors.New("la skin es demasiado grande")
	}
	cfg, err := png.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	// 64×64, o 64×32 las anteriores a la 1.8.
	if cfg.Width != skinWidth || (cfg.Height != skinWidth && cfg.Height != skinWidth/2) {
		return nil, errors.New("la skin no tiene las medidas de una skin")
	}
	skin, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}

	small := image.NewNRGBA(image.Rect(0, 0, faceSide, faceSide))
	draw.Draw(small, small.Bounds(), skin, faceAt, draw.Src)
	for i := 3; i < len(small.Pix); i += 4 {
		small.Pix[i] = 0xff // como en el juego, la cara no tiene transparencia
	}
	if cfg.Height == skinWidth || !opaqueHat(skin) {
		draw.Draw(small, small.Bounds(), skin, hatAt, draw.Over)
	}

	big := image.NewNRGBA(image.Rect(0, 0, faceSide*scale, faceSide*scale))
	for y := range faceSide * scale {
		for x := range faceSide * scale {
			big.SetNRGBA(x, y, small.NRGBAAt(x/scale, y/scale))
		}
	}
	var out bytes.Buffer
	if err := png.Encode(&out, big); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}

// opaqueHat reconoce las skins antiguas con la zona del sombrero rellena de un color: el juego no la dibuja.
func opaqueHat(skin image.Image) bool {
	for y := range skinWidth / 2 {
		for x := skinWidth / 2; x < skinWidth; x++ {
			if color.NRGBAModel.Convert(skin.At(x, y)).(color.NRGBA).A < 128 {
				return false
			}
		}
	}
	return true
}
