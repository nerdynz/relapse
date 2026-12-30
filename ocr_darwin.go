package main

import (
	"errors"
	"fmt"
	"image"
	"runtime"
	"strings"
	"sync"
	"unicode/utf16"
	"unsafe"

	"github.com/ebitengine/purego"
	"github.com/ebitengine/purego/objc"
)

// Text is read with Vision's VNRecognizeTextRequest, called with purego so
// that the app builds with cgo off.

type cgRect struct{ X, Y, W, H float64 }

type nsRange struct{ Location, Length uint }

const (
	frameworks                     = "/System/Library/Frameworks/"
	kCGImageAlphaNoneSkipLast      = 5
	vnTextRecognitionLevelAccurate = 0
)

var (
	cfDataCreate                 func(alloc uintptr, bytes unsafe.Pointer, length int) uintptr
	cfRelease                    func(obj uintptr)
	cgColorSpaceCreateDeviceRGB  func() uintptr
	cgDataProviderCreateWithData func(data uintptr) uintptr
	cgImageCreate                func(w, h, bitsPerComponent, bitsPerPixel, bytesPerRow, space uintptr, info uint32, provider, decode uintptr, interpolate bool, intent int32) uintptr
	autoreleasePoolPush          func() uintptr
	autoreleasePoolPop           func(pool uintptr)
)

// loadVision loads the frameworks, once.
var loadVision = sync.OnceValue(func() error {
	for _, f := range []struct {
		fn        any
		lib, name string
	}{
		{nil, frameworks + "Vision.framework/Vision", ""},
		{&cfDataCreate, frameworks + "CoreFoundation.framework/CoreFoundation", "CFDataCreate"},
		{&cfRelease, frameworks + "CoreFoundation.framework/CoreFoundation", "CFRelease"},
		{&cgColorSpaceCreateDeviceRGB, frameworks + "CoreGraphics.framework/CoreGraphics", "CGColorSpaceCreateDeviceRGB"},
		{&cgDataProviderCreateWithData, frameworks + "CoreGraphics.framework/CoreGraphics", "CGDataProviderCreateWithCFData"},
		{&cgImageCreate, frameworks + "CoreGraphics.framework/CoreGraphics", "CGImageCreate"},
		{&autoreleasePoolPush, "/usr/lib/libobjc.A.dylib", "objc_autoreleasePoolPush"},
		{&autoreleasePoolPop, "/usr/lib/libobjc.A.dylib", "objc_autoreleasePoolPop"},
	} {
		lib, err := purego.Dlopen(f.lib, purego.RTLD_LAZY|purego.RTLD_GLOBAL)
		if err != nil {
			return err
		}
		if f.fn == nil {
			continue
		}
		sym, err := purego.Dlsym(lib, f.name)
		if err != nil {
			return err
		}
		purego.RegisterFunc(f.fn, sym)
	}
	return nil
})

// recognizeText reads the text in img. The boxes it returns are in img's
// coordinates.
func recognizeText(img *image.RGBA) ([]recognizedLine, error) {
	if img.Bounds().Empty() {
		return nil, nil
	}
	if err := loadVision(); err != nil {
		return nil, fmt.Errorf("load Vision: %w", err)
	}
	// An autorelease pool belongs to its thread.
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	defer autoreleasePoolPop(autoreleasePoolPush())

	cgImage := newCGImage(img)
	if cgImage == 0 {
		return nil, errors.New("cannot make a CGImage of the capture")
	}
	defer cfRelease(cgImage)

	sel := objc.RegisterName
	req := objc.ID(objc.GetClass("VNRecognizeTextRequest")).Send(sel("new"))
	defer req.Send(sel("release"))
	req.Send(sel("setRecognitionLevel:"), vnTextRecognitionLevelAccurate)
	// Correcting to dictionary words spoils the code, paths and URLs that
	// screens are full of.
	req.Send(sel("setUsesLanguageCorrection:"), false)
	req.Send(sel("setPreferBackgroundProcessing:"), true)

	options := objc.ID(objc.GetClass("NSDictionary")).Send(sel("dictionary"))
	handler := objc.ID(objc.GetClass("VNImageRequestHandler")).Send(sel("alloc")).
		Send(sel("initWithCGImage:options:"), cgImage, options)
	defer handler.Send(sel("release"))

	requests := objc.ID(objc.GetClass("NSArray")).Send(sel("arrayWithObject:"), req)
	var nsErr objc.ID
	if !objc.Send[bool](handler, sel("performRequests:error:"), requests, unsafe.Pointer(&nsErr)) {
		if nsErr == 0 {
			return nil, errors.New("Vision failed")
		}
		return nil, fmt.Errorf("Vision: %s", goString(nsErr.Send(sel("localizedDescription"))))
	}

	var lines []recognizedLine
	results := req.Send(sel("results"))
	for i := range objc.Send[uint](results, sel("count")) {
		candidates := results.Send(sel("objectAtIndex:"), i).Send(sel("topCandidates:"), uint(1))
		if objc.Send[uint](candidates, sel("count")) == 0 {
			continue
		}
		text := candidates.Send(sel("objectAtIndex:"), uint(0))
		var line recognizedLine
		for _, w := range splitWords(goString(text.Send(sel("string")))) {
			box := text.Send(sel("boundingBoxForRange:error:"), w.at, unsafe.Pointer(nil))
			if box == 0 {
				continue
			}
			r := objc.Send[cgRect](box, sel("boundingBox"))
			line = append(line, recognizedWord{w.text, imageBox(r, img.Bounds())})
		}
		if len(line) > 0 {
			lines = append(lines, line)
		}
	}
	return lines, nil
}

// imageBox turns a box of Vision's, from 0 to 1 with y going up, into one
// in the image at b.
func imageBox(r cgRect, b image.Rectangle) image.Rectangle {
	w, h := float64(b.Dx()), float64(b.Dy())
	return image.Rect(int(r.X*w), int((1-r.Y-r.H)*h), int((r.X+r.W)*w+0.5), int((1-r.Y)*h+0.5)).Add(b.Min).Intersect(b)
}

// newCGImage copies img into a CGImage, which the caller releases.
func newCGImage(img *image.RGBA) uintptr {
	w, h := img.Rect.Dx(), img.Rect.Dy()
	pix := img.Pix
	if img.Stride != w*4 {
		pix = make([]byte, 0, w*4*h)
		for y := range h {
			pix = append(pix, img.Pix[y*img.Stride:][:w*4]...)
		}
	}
	data := cfDataCreate(0, unsafe.Pointer(&pix[0]), w*4*h)
	runtime.KeepAlive(pix)
	if data == 0 {
		return 0
	}
	defer cfRelease(data)
	provider := cgDataProviderCreateWithData(data)
	if provider == 0 {
		return 0
	}
	defer cfRelease(provider)
	space := cgColorSpaceCreateDeviceRGB()
	defer cfRelease(space)
	return cgImageCreate(uintptr(w), uintptr(h), 8, 32, uintptr(w*4), space, kCGImageAlphaNoneSkipLast, provider, 0, false, 0)
}

type wordRange struct {
	text string
	at   nsRange
}

// splitWords splits a line at its spaces, with where each word is in it in
// UTF-16 units, as an NSString counts.
func splitWords(line string) []wordRange {
	var out []wordRange
	at := uint(0)
	for part := range strings.SplitSeq(line, " ") {
		n := uint(len(utf16.Encode([]rune(part))))
		if n > 0 {
			out = append(out, wordRange{part, nsRange{at, n}})
		}
		at += n + 1
	}
	return out
}

func goString(s objc.ID) string {
	if s == 0 {
		return ""
	}
	p := objc.Send[unsafe.Pointer](s, objc.RegisterName("UTF8String"))
	if p == nil {
		return ""
	}
	n := 0
	for *(*byte)(unsafe.Add(p, n)) != 0 {
		n++
	}
	return string(unsafe.Slice((*byte)(p), n))
}
