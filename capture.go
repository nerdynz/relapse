package main

import (
	"context"
	"errors"
	"fmt"
	"image"
	"math"
	"os"
	"path/filepath"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/plugins/screencapture"
	"github.com/gen2brain/webp"
	"github.com/nfnt/resize"
	"golang.org/x/image/draw"
)

type ScreenCapturer struct{}

// CaptureImage grabs every display via ScreenCaptureKit and stitches them
// as laid out on the desktop, at the highest display scale so Retina keeps its
// pixels. Returns the image, each display's rect (before shifting to 0,0, see
// GlimpsePool) and the scale for converting window points to pixels.
func (cap *ScreenCapturer) CaptureImage(ctx context.Context) (*image.RGBA, []image.Rectangle, int, error) {
	displays := mygo.Screen.Displays()
	if len(displays) == 0 {
		return nil, nil, 0, errors.New("no displays")
	}
	scale := 1
	for _, d := range displays {
		scale = max(scale, int(math.Ceil(d.ScaleFactor)))
	}
	screens := displayRects(displays)
	for i, r := range screens {
		screens[i] = image.Rect(r.Min.X*scale, r.Min.Y*scale, r.Max.X*scale, r.Max.Y*scale)
	}
	desktop := screens[0]
	for _, r := range screens[1:] {
		desktop = desktop.Union(r)
	}
	canvas := image.NewRGBA(image.Rect(0, 0, desktop.Dx(), desktop.Dy()))
	for i, d := range displays {
		img, err := screencapture.Capture(ctx, screencapture.DisplaySource(d.ID), screencapture.Options{})
		if err != nil {
			return nil, nil, 0, fmt.Errorf("capture display %d: %w", d.ID, err)
		}
		at := screens[i].Sub(desktop.Min)
		if img.Bounds().Size() == at.Size() {
			draw.Draw(canvas, at, img, img.Bounds().Min, draw.Src)
		} else {
			draw.ApproxBiLinear.Scale(canvas, at, img, img.Bounds(), draw.Src, nil)
		}
	}
	return canvas, screens, scale, nil
}

// GetScreenInfo lists on-screen windows front to back. Higher Layer means
// further back.
func (cap *ScreenCapturer) GetScreenInfo(ctx context.Context) ([]*ScreenWindow, error) {
	wins, err := screencapture.Windows(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]*ScreenWindow, 0, len(wins))
	for i, w := range wins {
		if w.App == "" || w.Bounds.Width <= 0 || w.Bounds.Height <= 0 {
			continue
		}
		out = append(out, &ScreenWindow{
			AppName:    w.App,
			Title:      w.Title,
			IsOnScreen: true,
			Layer:      (i + 1) * 10,
			Bounds:     ScreenWindowBounds{X: w.Bounds.X, Y: w.Bounds.Y, Width: w.Bounds.Width, Height: w.Bounds.Height},
		})
	}
	return out, nil
}

func (cap *ScreenCapturer) ImageFromWebp(imgPath string) (image.Image, error) {
	// Open the PNG image file
	file, err := os.Open(imgPath) // THIS IS WEBP deal with that...
	if err != nil {
		return nil, fmt.Errorf("Error opening the file: %s with err %v", imgPath, err)
	}
	defer file.Close()
	wbp, err := webp.Decode(file)
	if err != nil {
		return nil, err
	}
	return wbp, nil
}

const (
	// Saved size relative to screen pixels.
	savedScale  = 0.6
	webpQuality = 60
)

func shrink(img *image.RGBA) image.Image {
	width := math.Round(float64(img.Bounds().Dx()) * savedScale)
	return resize.Resize(uint(width), 0, img, resize.Lanczos3)
}

// sameScreen ignores tiny changes like the menu bar clock (up to 1 pixel in
// 10,000).
func sameScreen(a, b image.Image) bool {
	x, ok := a.(*image.RGBA)
	y, ok2 := b.(*image.RGBA)
	if !ok || !ok2 || x.Rect != y.Rect || len(x.Pix) != len(y.Pix) {
		return false
	}
	const tolerance = 12 // per-channel noise threshold
	allowed := len(x.Pix) / 4 / 10000
	for i := 0; i+3 < len(x.Pix); i += 4 {
		for c := i; c < i+3; c++ {
			if d := int(x.Pix[c]) - int(y.Pix[c]); d > tolerance || d < -tolerance {
				if allowed--; allowed < 0 {
					return false
				}
				break
			}
		}
	}
	return true
}

// SaveWebp expects img already shrunk.
func (cap *ScreenCapturer) SaveWebp(fullpath string, filename string, img image.Image) (string, error) {
	fullFilePath := filepath.Join(fullpath, filename)
	if err := os.MkdirAll(fullpath, os.ModePerm); err != nil {
		return "", err
	}
	file, err := os.Create(fullFilePath)
	if err != nil {
		return "", err
	}
	defer file.Close()
	if err := webp.Encode(file, img, webp.Options{Quality: webpQuality}); err != nil {
		return "", err
	}
	return fullFilePath, nil
}
