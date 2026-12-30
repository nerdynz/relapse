package main

import (
	"image"
	"image/color"
	"testing"
)

// TestWebpRoundTrip saves a capture scaled to 60%, and
// reads it back as the viewer does.
func TestWebpRoundTrip(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 1000, 500))
	for y := range 500 {
		for x := range 1000 {
			img.Set(x, y, color.RGBA{R: uint8(x), G: uint8(y), B: 128, A: 255})
		}
	}
	c := &ScreenCapturer{}
	path, err := c.SaveWebp(t.TempDir(), "capture.webp", shrink(img))
	if err != nil {
		t.Fatal(err)
	}
	got, err := c.ImageFromWebp(path)
	if err != nil {
		t.Fatal(err)
	}
	if b := got.Bounds(); b.Dx() != 600 || b.Dy() != 300 {
		t.Errorf("decoded %v, want 600×300", b)
	}
}
