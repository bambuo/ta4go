package charting_test

import (
	"bytes"
	"image"
	"image/png"
)

func decodePNG(t interface{ Helper() }, data []byte) (image.Image, image.Point, error) {
	t.Helper()
	decoded, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, image.Point{}, err
	}
	return decoded, decoded.Bounds().Size(), nil
}
