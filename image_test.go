package main

import (
	"image"
	_ "image/png" // Required for initializing the PNG decoder
	"testing"
)

func TestRect1(t *testing.T) {
	// A fixed screen: getScreens asks the app, which a test does not run, and
	// waits for it forever.
	gp := NewBlankImageGlimpsePool([]image.Rectangle{image.Rect(0, 0, 1400, 800)})
	gp.AddFromBounds("alpha", 10, 300, 200, 1100, 400)
	gp.AddFromBounds("bravo", 20, 0, 100, 1200, 600)    // if the image is in front and contains, then we test the outer
	gp.AddFromBounds("charlie", 30, 100, 400, 800, 500) // if the image is in front and contains, then we test the outer

	// glimpses = append(glimpses, img1)
	// glimpses = append(glimpses, img2)
	// glimpses = append(glimpses, img3)

	// newMinX := img1.Min.X
	// newMaxX := img1.Max.X

	// newMinY := img1.Min.Y
	// newMaxY := img1.Max.Y

	// if img1.Min.X < img2.Min.X && img1.Min.Y < img2.Min.Y {
	// }

	// if img1.Max.X > img2.Max.X && img1.Max.Y > img2.Max.Y {
	// }

	// if img1.Min.X <= img2.Min.X {
	// 	newMinX = img1.Min.X

	// 	if img1.Max.X < img2.Min.X {
	// 		// no overlap, this image's x is unchanged
	// 		newMaxX = img1.Max.X
	// 	}
	// 	if img1.Max.X > img2.Min.X {
	// 		// it overlaps so the max now becomes the min
	// 		newMaxX = img2.Min.X
	// 	}
	// }

	// if img1.Min.Y <= img2.Min.Y {
	// 	newMinY = img1.Min.Y

	// 	if img1.Max.Y <= img2.Min.Y {
	// 		// no overlap, this image's x is unchanged
	// 		newMaxY = img1.Max.Y
	// 	}
	// 	if img1.Max.Y >= img2.Min.Y {
	// 		// it overlaps so the max now becomes the min
	// 		newMaxY = img2.Min.Y
	// 	}
	// }
	// imgLeftFinal := image.Rect(newMinX, newMinY, newMaxX, newMaxY)

	// logRect("Rect", t, imgLeftFinal)

	// eh

	// newGlimpses := DisectGlimpses(img1, img2)
	// for _, g := range newGlimpses {
	// 	glimpses = append(glimpses, g)
	// }
	// newGlimpses = DisectGlimpses(img2, img3)
	// for _, g := range newGlimpses {
	// 	glimpses = append(glimpses, g)
	// }

	// err := glimpses.RenderAsFile(1400, 800)
	// if err != nil {
	// 	t.Fatalf("render failed %v", err)
	// }
}
