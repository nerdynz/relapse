package main

import (
	"bytes"
	"compress/gzip"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"runtime"
	"strings"
)

type recognizedLine []recognizedWord

type recognizedWord struct {
	text string
	box  image.Rectangle
}

// textLine is how OCR lines are stored. Coordinates are 0..textScale so they
// don't depend on the saved image size.
type textLine struct {
	Y     uint16     `json:"y"`
	H     uint16     `json:"h"`
	Words []textWord `json:"w"`
}

type textWord struct {
	Text string `json:"t"`
	X    uint16 `json:"x"`
	W    uint16 `json:"w"`
}

const textScale = 65535

// textReading: Vision is macOS only.
const textReading = runtime.GOOS == "darwin"

var errTextReadingOff = errors.New("reading text is off")

func (srv *server) readsText() bool {
	return textReading && srv.settings.Get().ReadText
}

// readText OCRs each display separately; Vision misses small text in very
// large images.
func readText(img *image.RGBA, screens []image.Rectangle) ([]textLine, error) {
	var desktop image.Rectangle
	for _, r := range screens {
		desktop = desktop.Union(r)
	}
	var out []textLine
	for _, r := range screens {
		lines, err := recognizeText(img.SubImage(r.Sub(desktop.Min)).(*image.RGBA))
		if err != nil {
			return nil, err
		}
		for _, l := range lines {
			out = append(out, newTextLine(l, img.Bounds()))
		}
	}
	return out, nil
}

func newTextLine(l recognizedLine, img image.Rectangle) textLine {
	across := func(x int) uint16 { return uint16(x * textScale / img.Dx()) }
	down := func(y int) uint16 { return uint16(y * textScale / img.Dy()) }
	var box image.Rectangle
	words := make([]textWord, len(l))
	for i, w := range l {
		box = box.Union(w.box)
		words[i] = textWord{Text: w.text, X: across(w.box.Min.X - img.Min.X), W: across(w.box.Dx())}
	}
	return textLine{Y: down(box.Min.Y - img.Min.Y), H: down(box.Dy()), Words: words}
}

func (srv *server) saveCaptureText(fullpath string, lines []textLine) error {
	var text strings.Builder
	for _, l := range lines {
		for i, w := range l.Words {
			if i > 0 {
				text.WriteByte(' ')
			}
			text.WriteString(w.Text)
		}
		text.WriteByte('\n')
	}
	var packed bytes.Buffer
	z := gzip.NewWriter(&packed)
	if err := json.NewEncoder(z).Encode(lines); err != nil {
		return err
	}
	if err := z.Close(); err != nil {
		return err
	}
	_, err := srv.db.Exec("INSERT OR REPLACE INTO capture_text (fullpath, text, lines) VALUES (?1, ?2, ?3)",
		fullpath, text.String(), packed.Bytes())
	return err
}

// LoadCaptureText returns nil if the capture hasn't been read.
func (srv *server) LoadCaptureText(ctx context.Context, fullpath string) ([]textLine, error) {
	var packed []byte
	err := srv.db.QueryRowContext(ctx, "SELECT lines FROM capture_text WHERE fullpath = ?1", fullpath).Scan(&packed)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	z, err := gzip.NewReader(bytes.NewReader(packed))
	if err != nil {
		return nil, fmt.Errorf("unpack text: %w", err)
	}
	var lines []textLine
	err = json.NewDecoder(z).Decode(&lines)
	return lines, err
}
