package main

import (
	"context"
	"image"
	"image/color"
	"image/draw"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	"golang.org/x/image/font"
	"golang.org/x/image/font/gofont/goregular"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/math/fixed"
)

// drawText draws lines of text, black on white, from at down.
func drawText(t *testing.T, img *image.RGBA, size float64, at image.Point, lines ...string) {
	t.Helper()
	f, err := opentype.Parse(goregular.TTF)
	if err != nil {
		t.Fatal(err)
	}
	face, err := opentype.NewFace(f, &opentype.FaceOptions{Size: size, DPI: 72})
	if err != nil {
		t.Fatal(err)
	}
	d := font.Drawer{Dst: img, Src: image.Black, Face: face}
	for i, l := range lines {
		d.Dot = fixed.P(at.X, at.Y+int(float64(i+1)*size*1.4))
		d.DrawString(l)
	}
}

// TestRecognizeText reads two displays with Vision, keeps the text, and
// loads it back.
func TestRecognizeText(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("needs Vision")
	}
	img := image.NewRGBA(image.Rect(0, 0, 3000, 1000))
	draw.Draw(img, img.Bounds(), image.NewUniform(color.White), image.Point{}, draw.Src)
	drawText(t, img, 26, image.Pt(100, 200), "The quick brown fox", "jumps over the dog")
	drawText(t, img, 26, image.Pt(2000, 600), "Second display here")

	// The second display is left of the main one, so its places start below 0.
	lines, err := readText(img, []image.Rectangle{image.Rect(0, 0, 1500, 1000), image.Rect(-1500, 0, 0, 1000)})
	if err != nil {
		t.Fatal(err)
	}

	db, err := openDB(filepath.Join(t.TempDir(), "a b.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	srv := &server{db: db}
	if err := srv.saveCaptureText("x.webp", lines); err != nil {
		t.Fatal(err)
	}
	if lines, err = srv.LoadCaptureText(context.Background(), "x.webp"); err != nil {
		t.Fatal(err)
	}
	if none, err := srv.LoadCaptureText(context.Background(), "unread.webp"); err != nil || none != nil {
		t.Errorf("text %v, %v of a capture not read; want none", none, err)
	}

	l := newTextLayout(lines, 3000, 1000)
	if len(l.lines) != 3 {
		t.Fatalf("read %d lines, want 3: %v", len(l.lines), lines)
	}
	if got, want := l.text(l.selected(0, 7)), "The quick brown fox\njumps over the dog"; got != want {
		t.Errorf("read %q, want %q", got, want)
	}
	// Words are where they were drawn.
	if b := l.words[0].box; b.X < 90 || b.X > 110 || b.Y < 190 || b.Y > 225 {
		t.Errorf("first word at %v, want about 100,210", b)
	}
	if w := l.words[8]; w.text != "Second" || w.box.X < 1990 || w.box.X > 2010 {
		t.Errorf("%q at %v, want Second at about 2000", w.text, w.box)
	}
	if l.words[1].box.X <= l.words[0].box.X+l.words[0].box.W/2 {
		t.Errorf("words share a box: %v, %v", l.words[0].box, l.words[1].box)
	}
}

// at makes a line of words 60 wide, 70 apart, on a capture of 1000×1000.
func at(x, y int, text string) textLine {
	place := func(v int) uint16 { return uint16(v * textScale / 1000) }
	l := textLine{Y: place(y), H: place(20)}
	for i, w := range strings.Fields(text) {
		l.Words = append(l.Words, textWord{Text: w, X: place(x + i*70), W: place(60)})
	}
	return l
}

// twoColumns has an indented column with a sidebar beside it.
func twoColumns() []textLine {
	return []textLine{
		at(500, 100, "side one"), at(100, 100, "func main"),
		at(140, 125, "run it"), at(500, 125, "side two"),
		at(100, 150, "end"),
		at(100, 300, "next part"),
	}
}

func TestTextLayoutKeepsToColumn(t *testing.T) {
	l := newTextLayout(twoColumns(), 1000, 1000)
	from, to := l.wordAt(ui.Point{X: 180, Y: 110}), l.wordAt(ui.Point{X: 110, Y: 310})
	want := "main\nrun it\nend\nnext"
	if got := l.text(l.selected(from, to)); got != want {
		t.Errorf("selected %q, want %q", got, want)
	}
	if got := l.text(l.selected(to, from)); got != want {
		t.Errorf("selected %q backwards, want %q", got, want)
	}
	// Into the sidebar, it takes both.
	to = l.wordAt(ui.Point{X: 580, Y: 135})
	if got, want := l.text(l.selected(from, to)), "main side one\nrun it side two"; got != want {
		t.Errorf("selected %q across, want %q", got, want)
	}
	if i := l.wordAt(ui.Point{X: 900, Y: 900}); i != -1 {
		t.Errorf("word %d off the text", i)
	}
}

func TestTextSelectAndCopy(t *testing.T) {
	v := newViewer()
	m := newMainUI(&fakeDays{})
	tt := ui.NewTester(func() {
		v.ctx = ui.Current()
		v.view(m)
	}, 800, 600)
	v.bitmap.Set(ui.NewBitmap(newTestImage(1000, 1000)))
	v.setText(newTextLayout(twoColumns(), 1000, 1000))
	tt.Frame()

	// on is where a place in the capture is in the window.
	on := func(x, y float32) ui.Point {
		b := v.el.Bounds()
		r := v.imageRect(v.bitmap.Peek(), b.W, b.H)
		return ui.Point{X: b.X + r.X + x*r.W/1000, Y: b.Y + r.Y + y*r.H/1000}
	}

	tt.Drag(on(180, 110), on(180, 135))
	if v.pan != (ui.Point{}) {
		t.Errorf("selecting panned to %v", v.pan)
	}
	if m.following.Peek() {
		t.Error("still following with text selected")
	}
	if !tt.Command("copy") || tt.Clipboard() != "main\nrun" {
		t.Errorf("copied %q, want main, run", tt.Clipboard())
	}

	// The menu copies the selection it opens on, else the word there.
	for _, c := range []struct {
		x, y float32
		want string
	}{{180, 110, "main\nrun"}, {110, 310, "next"}} {
		tt.MoveTo(on(c.x, c.y))
		tt.RightClickAt(on(c.x, c.y))
		if err := tt.ChooseMenuItem("Copy"); err != nil {
			t.Fatal(err)
		}
		if got := tt.Clipboard(); got != c.want {
			t.Errorf("the menu copied %q, want %q", got, c.want)
		}
	}

	// Off the text a drag pans, keeping the selection; a click drops it.
	tt.Drag(on(700, 700), on(750, 700))
	if v.pan.X == 0 {
		t.Error("a drag off the text did not pan")
	}
	if v.selection() == nil {
		t.Error("panning dropped the selection")
	}
	tt.ClickAt(on(700, 700))
	if v.selection() != nil {
		t.Error("a click off the text kept the selection")
	}

	// A double click takes the word, a third the line, neither zooming.
	for clicks, want := range map[int]string{2: "next", 3: "next part"} {
		tt.PressButton(on(110, 310), 0, clicks)
		tt.ReleaseButton(on(110, 310), 0)
		tt.Key(ui.Cmd, ui.KeyC)
		if got := tt.Clipboard(); got != want {
			t.Errorf("%d clicks copied %q, want %q", clicks, got, want)
		}
	}
	if v.zoom.Peek() != 1 {
		t.Errorf("zoomed to %v", v.zoom.Peek())
	}
}
