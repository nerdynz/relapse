package main

import (
	"context"
	"fmt"
	"math"
	"slices"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sirupsen/logrus"
)

// viewer shows the capture chosen, which it decodes off the main thread,
// fitted to its box, then zoomed and panned. Its methods run on the main
// thread.
type viewer struct {
	ctx *ui.Context
	el  ui.Element

	// bitmap is the capture shown, nil when there is none; want is the
	// path of the one to show, which may still be decoding.
	bitmap *ui.Signal[*ui.Bitmap]
	want   string
	// requests takes the path to decode next: a newer one replaces one
	// that waits, so scrubbing decodes only where it stops.
	requests chan string
	cache    bitmapCache

	// zoom is the scale past fitting the box; pan moves the image from its
	// center, in DIPs.
	zoom *ui.Signal[float32]
	pan  ui.Point

	// loadText loads the text read in a capture; text is that of the
	// capture shown, nil until it loads. overText is whether the pointer is
	// over some.
	loadText func(ctx context.Context, path string) ([]textLine, error)
	// loadSummary loads a capture's summary; summary is that of the capture
	// shown, nil while it has none.
	loadSummary func(ctx context.Context, path string) (*captureSummary, error)
	summary     *ui.Signal[*captureSummary]
	// showSummary is whether the summary shows, which its button toggles.
	showSummary *ui.Signal[bool]
	text        *textLayout
	overText    *ui.Signal[bool]
	// anchor and focus are the words the selection starts and ends at, -1
	// for none.
	anchor, focus int
}

func newViewer() *viewer {
	return &viewer{
		bitmap:      ui.NewSignal[*ui.Bitmap](nil),
		requests:    make(chan string, 1),
		cache:       bitmapCache{max: 6},
		zoom:        ui.NewSignal[float32](1),
		overText:    ui.NewSignal(false),
		summary:     ui.NewSignal[*captureSummary](nil),
		showSummary: ui.NewSignal(true),
		anchor:      -1,
		focus:       -1,
	}
}

var (
	viewerBackground = s.LightDark(s.Hex("#e4e4e6"), s.Hex("#141414"))
	overlayPanel     = s.Of(s.Position(s.Absolute), s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(2), s.Padding(3),
		s.Radius(8), s.Background(s.Palette.Surface.Alpha(0.92)), s.BorderWidth(1), s.BorderColor(s.Palette.Border),
		s.Shadow(s.BoxShadow{Y: 2, Blur: 10, Color: s.RGBA(0, 0, 0, 0.18)}))
	zoomButton = s.Of(s.Height(24), s.MinWidth(28), s.Padding(0, 6), s.Radius(5), s.Align(s.Center), s.Justify(s.Center),
		s.FontSize(13), s.Hover(s.Background(s.Palette.SurfaceHover)), s.Pressed(s.Background(s.Palette.SurfacePressed)))
	zoomLabel      = s.Of(s.Width(44), s.FontSize(12), s.TextAlign(s.Center), s.TextColor(s.Palette.TextMuted))
	selectionColor = s.RGBA(10, 132, 255, 0.35)
	// The summary's button, in the panel of the time: dim while it is hidden.
	summaryButton = s.Of(s.Width(22), s.Height(20), s.Radius(5), s.Align(s.Center), s.Justify(s.Center), s.NoShrink(true),
		s.Hover(s.Background(s.Palette.SurfaceHover)), s.Pressed(s.Background(s.Palette.SurfacePressed)))
	summaryIcon = svgIcon(`<path d="M3 4h10M3 8h10M3 12h6"/>`)
	emptyText   = s.Of(s.FontSize(14), s.TextColor(s.Palette.TextMuted))
)

// zoomScrollDistance is how far a scroll goes, in DIPs, to zoom by 10%: a
// wheel's notch is 40 on macOS.
const zoomScrollDistance = 30

// dragDistance is how far a press moves, in DIPs, before it is a drag.
const dragDistance = 3

func (v *viewer) view(m *mainUI) {
	// The decoder lasts as long as the window.
	go v.decode(v.ctx, v.requests)
	ui.OnCleanup(func() { close(v.requests) })

	ui.Shortcut(ui.Cmd, ui.KeyC, v.copy)

	// A drag from text selects it; from anywhere else it pans.
	var dragging, selecting, moved bool
	// at is where the pointer is, for the menu, which is not told.
	var from, last, at ui.Point
	selectWords := func(anchor, focus int) {
		// The next capture would take the selection away.
		m.following.Set(false)
		v.selectWords(anchor, focus)
	}
	v.el = ui.Box().Label("Capture").
		Style(s.Grow(1), s.MinHeight(0), s.Overflow(s.Clip), s.Background(viewerBackground),
			s.Align(s.Center), s.Justify(s.Center),
			s.Dynamic(func() s.Attr {
				if v.bitmap.Get() == nil {
					return s.Cursor(s.CursorDefault)
				}
				if v.overText.Get() {
					return s.Cursor(s.CursorText)
				}
				return s.Cursor(s.CursorGrab)
			})).
		Draw(v.draw).
		OnPointerMove(func(x, y float32) {
			at = ui.Point{X: x, Y: y}
			v.overText.Set(v.wordAt(x, y) >= 0)
		}).
		ContextMenu(func(menu *ui.Menu) {
			// Off the selection, it is for the word there.
			if word := v.wordAt(at.X, at.Y); word >= 0 && !v.isSelected(word) {
				selectWords(word, word)
			}
			menu.Item("Copy").Shortcut(ui.Cmd, ui.KeyC).Disabled(len(v.selection()) == 0).OnClick(v.copy)
		}).
		OnPointer(func(ev ui.PointerEvent) {
			at = ui.Point{X: ev.X, Y: ev.Y}
			switch ev.Kind {
			case ui.PointerPress:
				from, moved = ui.Point{X: ev.X, Y: ev.Y}, false
				if word := v.wordAt(ev.X, ev.Y); ev.Button == 0 && word >= 0 {
					switch ev.Clicks {
					case 1:
						selecting = true
						v.selectWords(word, -1)
					case 2:
						selectWords(word, word)
					default:
						l := v.text.lines[v.text.words[word].line]
						selectWords(l.first, l.last)
					}
					return
				}
				if ev.Button == 0 && ev.Clicks == 2 {
					if v.zoom.Peek() == 1 {
						v.zoomAt(2, ev.X, ev.Y)
					} else {
						v.reset()
					}
					return
				}
				dragging, last = ev.Button == 0, ui.Point{X: ev.X, Y: ev.Y}
			case ui.PointerMove:
				if max(math.Abs(float64(ev.X-from.X)), math.Abs(float64(ev.Y-from.Y))) > dragDistance {
					moved = true
				}
				if selecting && moved && v.text != nil {
					selectWords(v.anchor, v.text.nearest(v.toImage(ev.X, ev.Y)))
				}
				if dragging {
					v.panBy(ev.X-last.X, ev.Y-last.Y)
					last = ui.Point{X: ev.X, Y: ev.Y}
				}
			case ui.PointerRelease, ui.PointerCancel:
				if dragging && !moved {
					v.selectWords(-1, -1)
				}
				dragging, selecting = false, false
			}
		}).
		OnScroll(func(ev ui.ScrollEvent) bool {
			// Scrolling zooms about the pointer, up to zoom in, as the wheel
			// did in the web viewer; with ⌥ it pans. A touchpad's coasting
			// after the fingers lift would zoom on its own, so it is left out.
			if ev.Mods&ui.Alt != 0 {
				v.panBy(-ev.DX, -ev.DY)
				return true
			}
			if ev.Momentum || ev.DY == 0 {
				return true
			}
			v.zoomAt(float32(math.Pow(1.1, float64(-ev.DY)/zoomScrollDistance)), ev.X, ev.Y)
			return true
		}).
		OnPinch(func(p ui.Pinch) { v.zoomAt(p.Scale, p.X, p.Y) }).
		Children(func() {
			ui.Show(func() bool { return v.bitmap.Get() == nil }, func() {
				ui.Text(func() string {
					if m.index.Get() < 0 {
						return "Loading…"
					}
					return "Nothing captured at " + m.slotTime(m.index.Get()).Format("3:04 PM")
				}).Style(emptyText)
			})
			ui.Row().Style(overlayPanel, s.Top(12), s.Right(12)).Children(func() {
				ui.ButtonBase().Label("Zoom Out (⌘-)").Tooltip("Zoom Out (⌘-)").Style(zoomButton).
					OnClick(func() { v.zoomBy(0.8) }).Children(func() { ui.Text("−") })
				ui.Text(func() string { return fmt.Sprintf("%.0f%%", v.zoom.Get()*100) }).Style(zoomLabel)
				ui.ButtonBase().Label("Zoom In (⌘=)").Tooltip("Zoom In (⌘=)").Style(zoomButton).
					OnClick(func() { v.zoomBy(1.25) }).Children(func() { ui.Text("+") })
				ui.ButtonBase().Label("Zoom to Fit (⌘0)").Tooltip("Zoom to Fit (⌘0)").Style(zoomButton).
					OnClick(v.reset).Children(func() { ui.Icon(fitIcon).Style(iconSize) })
			})
			ui.Show(func() bool { return m.current() != nil && m.current().IsReal }, func() {
				ui.Column().Style(overlayPanel, s.Direction(s.Vertical), s.Align(s.Start), s.Gap(3),
					s.Bottom(12), s.Left(12), s.Padding(5, 10), s.MaxWidth(620)).Children(func() {
					hasSummary := func() bool { e := v.summary.Get(); return e != nil && e.Description != "" }
					ui.Show(func() bool { return hasSummary() && v.showSummary.Get() }, func() {
						ui.Text(func() string {
							if e := v.summary.Get(); e != nil {
								return e.Description
							}
							return ""
						}).Style(s.FontSize(13), s.FontWeight(s.Semibold))
						ui.Text(func() string {
							if e := v.summary.Get(); e != nil {
								return e.details()
							}
							return ""
						}).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
					})
					ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(6)).Children(func() {
						ui.Text(func() string {
							c := m.current()
							if c == nil {
								return ""
							}
							return m.slotTime(m.index.Get()).Format("Mon 2 Jan, 3:04:05 PM") + "  ·  " + c.AppName
						}).Style(s.FontSize(12), s.NoWrap(true))
						ui.Show(hasSummary, func() {
							tip := func() string {
								if v.showSummary.Get() {
									return "Hide Summary"
								}
								return "Show Summary"
							}
							ui.ButtonBase().Label("Toggle Summary").Tooltip(tip).Checked(v.showSummary.Get).
								Style(summaryButton, s.Dynamic(func() s.Attr {
									if v.showSummary.Get() {
										return s.TextColor(s.Palette.Text)
									}
									return s.TextColor(s.Palette.TextMuted)
								})).
								OnClick(func() { v.showSummary.Set(!v.showSummary.Peek()) }).
								Children(func() { ui.Icon(summaryIcon).Style(s.Width(14), s.Height(14)) })
						})
					})
				})
			})
		})
	ui.Effect(func() {
		v.bitmap.Get()
		v.zoom.Get()
		v.el.Repaint()
	})
}

// show shows the capture at path, "" for none. The capture shown before
// stays while the next decodes.
func (v *viewer) show(path string) {
	v.want = path
	if path == "" {
		v.present(nil)
		return
	}
	if bm := v.cache.get(path); bm != nil {
		v.present(bm)
		return
	}
	select {
	case <-v.requests:
	default:
	}
	v.requests <- path
}

func (v *viewer) decode(c *ui.Context, requests <-chan string) {
	for path := range requests {
		img, err := (&ScreenCapturer{}).ImageFromWebp(path)
		var bm *ui.Bitmap
		if err == nil {
			bm = ui.NewBitmap(img)
		}
		c.Post(func() {
			if err != nil {
				logrus.Errorf("decode %s: %v", path, err)
				if path == v.want {
					v.present(nil)
				}
				return
			}
			v.cache.put(path, bm)
			if path == v.want {
				v.present(bm)
			}
		})
	}
}

// present shows bm, the capture wanted, or nothing, and loads its text.
func (v *viewer) present(bm *ui.Bitmap) {
	v.bitmap.Set(bm)
	v.setText(nil)
	v.summary.Set(nil)
	if bm != nil {
		v.fetchText(v.want, bm)
		v.fetchSummary(v.want, bm)
	}
}

// summaryWritten is told of each capture whose summary has been written, which
// is a little after it is saved.
func (v *viewer) summaryWritten(path string) {
	if bm := v.bitmap.Peek(); bm != nil && path == v.want {
		v.fetchSummary(path, bm)
	}
}

func (v *viewer) fetchSummary(path string, bm *ui.Bitmap) {
	if v.loadSummary == nil {
		return
	}
	go func() {
		e, err := v.loadSummary(context.Background(), path)
		if err != nil {
			logrus.Errorf("load summary of %s: %v", path, err)
			return
		}
		v.ctx.Post(func() {
			if bm == v.bitmap.Peek() {
				v.summary.Set(e)
			}
		})
	}()
}

func (v *viewer) fetchText(path string, bm *ui.Bitmap) {
	if v.loadText == nil {
		return
	}
	go func() {
		lines, err := v.loadText(context.Background(), path)
		if err != nil {
			logrus.Errorf("load text of %s: %v", path, err)
			return
		}
		w, h := bm.Size()
		text := newTextLayout(lines, float32(w), float32(h))
		v.ctx.Post(func() {
			if bm == v.bitmap.Peek() {
				v.setText(text)
			}
		})
	}()
}

func (v *viewer) setText(text *textLayout) {
	v.text = text
	v.overText.Set(false)
	v.selectWords(-1, -1)
}

// toImage returns where x, y (in the box) is in the capture, in its pixels.
func (v *viewer) toImage(x, y float32) ui.Point {
	bm := v.bitmap.Peek()
	b := v.el.Bounds()
	bw, bh := bm.Size()
	r := v.imageRect(bm, b.W, b.H)
	return ui.Point{X: (x - r.X) * float32(bw) / r.W, Y: (y - r.Y) * float32(bh) / r.H}
}

// wordAt returns the word at x, y (in the box), -1 for none.
func (v *viewer) wordAt(x, y float32) int {
	if v.text == nil || v.bitmap.Peek() == nil {
		return -1
	}
	return v.text.wordAt(v.toImage(x, y))
}

func (v *viewer) selectWords(anchor, focus int) {
	v.anchor, v.focus = anchor, focus
	if v.el.Valid() {
		v.el.Repaint()
	}
}

// selection returns what is selected, nil for nothing.
func (v *viewer) selection() []textRun {
	if v.text == nil {
		return nil
	}
	return v.text.selected(v.anchor, v.focus)
}

func (v *viewer) isSelected(word int) bool {
	return slices.ContainsFunc(v.selection(), func(r textRun) bool { return word >= r.first && word <= r.last })
}

// copy puts the text selected on the clipboard.
func (v *viewer) copy() {
	if runs := v.selection(); len(runs) > 0 {
		v.ctx.WriteClipboard(v.text.text(runs))
	}
}

// imageRect is where the bitmap shows in a box of w×h at 0,0.
func (v *viewer) imageRect(bm *ui.Bitmap, w, h float32) ui.Rect {
	bw, bh := bm.Size()
	scale := min(w/float32(bw), h/float32(bh)) * v.zoom.Peek()
	iw, ih := float32(bw)*scale, float32(bh)*scale
	return ui.Rect{X: (w-iw)/2 + v.pan.X, Y: (h-ih)/2 + v.pan.Y, W: iw, H: ih}
}

func (v *viewer) draw(p *ui.Painter, r ui.Rect) {
	bm := v.bitmap.Peek()
	if bm == nil {
		return
	}
	img := v.imageRect(bm, r.W, r.H)
	img.X += r.X
	img.Y += r.Y
	bw, _ := bm.Size()
	scale := img.W / float32(bw)
	p.Clip(r, 0, func() {
		p.Image(bm, img, ui.FillBox)
		for _, run := range v.selection() {
			b := v.text.box(run)
			p.Fill(ui.Rect{X: img.X + b.X*scale, Y: img.Y + b.Y*scale, W: b.W * scale, H: b.H * scale}, selectionColor, 2)
		}
	})
}

func (v *viewer) panBy(dx, dy float32) {
	if v.bitmap.Peek() == nil {
		return
	}
	v.pan.X += dx
	v.pan.Y += dy
	v.el.Repaint()
}

// zoomBy zooms about the middle of the box.
func (v *viewer) zoomBy(factor float32) {
	b := v.el.Bounds()
	v.zoomAt(factor, b.W/2, b.H/2)
}

// zoomAt zooms by factor, keeping the point of the image at x, y (in the
// box) where it is.
func (v *viewer) zoomAt(factor, x, y float32) {
	bm := v.bitmap.Peek()
	if bm == nil {
		return
	}
	b := v.el.Bounds()
	before := v.imageRect(bm, b.W, b.H)
	u, w := (x-before.X)/before.W, (y-before.Y)/before.H
	zoom := min(max(v.zoom.Peek()*factor, 0.1), 12)
	v.zoom.Set(zoom)
	after := v.imageRect(bm, b.W, b.H)
	v.pan.X += x - (after.X + u*after.W)
	v.pan.Y += y - (after.Y + w*after.H)
	v.el.Repaint()
}

func (v *viewer) reset() {
	v.zoom.Set(1)
	v.pan = ui.Point{}
	if v.el.Valid() {
		v.el.Repaint()
	}
}

// bitmapCache keeps the bitmaps shown last, for going back and forth.
type bitmapCache struct {
	max   int
	paths []string
	bms   map[string]*ui.Bitmap
}

func (c *bitmapCache) get(path string) *ui.Bitmap { return c.bms[path] }

func (c *bitmapCache) put(path string, bm *ui.Bitmap) {
	if c.bms == nil {
		c.bms = map[string]*ui.Bitmap{}
	}
	if _, ok := c.bms[path]; ok {
		return
	}
	c.bms[path] = bm
	c.paths = append(c.paths, path)
	if len(c.paths) > c.max {
		delete(c.bms, c.paths[0])
		c.paths = c.paths[1:]
	}
}
