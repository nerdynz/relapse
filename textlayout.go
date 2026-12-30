package main

import (
	"cmp"
	"slices"
	"strings"

	"github.com/egoist/mygo/ui"
)

// textLayout is the text of a capture in reading order, for selecting it
// word by word. Its places are in the capture's pixels.
type textLayout struct {
	lines []layoutLine
	words []layoutWord
}

type layoutLine struct {
	box ui.Rect
	// first and last are the line's words.
	first, last int
	// row counts the rows of the screen: lines side by side share one.
	row int
	// left and right are the sides of the block of text the line is in.
	left, right float32
}

type layoutWord struct {
	text string
	box  ui.Rect
	line int
}

// newTextLayout lays lines out over a capture of w×h.
func newTextLayout(lines []textLine, w, h float32) *textLayout {
	type line struct {
		layoutLine
		words []layoutWord
	}
	var ls []line
	for _, l := range lines {
		if len(l.Words) == 0 {
			continue
		}
		var nl line
		y, lh := float32(l.Y)*h/textScale, float32(l.H)*h/textScale
		for _, word := range l.Words {
			box := ui.Rect{X: float32(word.X) * w / textScale, Y: y, W: float32(word.W) * w / textScale, H: lh}
			nl.words = append(nl.words, layoutWord{text: word.Text, box: box})
			nl.box = union(nl.box, box)
		}
		ls = append(ls, nl)
	}

	// Rows from the top, each from the left.
	middle := func(l line) float32 { return l.box.Y + l.box.H/2 }
	slices.SortStableFunc(ls, func(a, b line) int { return cmp.Compare(middle(a), middle(b)) })
	start := 0
	for i := range ls {
		if i > 0 {
			ls[i].row = ls[i-1].row
			if middle(ls[i])-middle(ls[start]) > min(ls[i].box.H, ls[start].box.H)/2 {
				ls[i].row++
				start = i
			}
		}
	}
	slices.SortStableFunc(ls, func(a, b line) int {
		return cmp.Or(cmp.Compare(a.row, b.row), cmp.Compare(a.box.X, b.box.X))
	})

	// Lines close to each other, of about the same size, are one block.
	block := make([]int, len(ls))
	for i := range block {
		block[i] = i
	}
	var root func(i int) int
	root = func(i int) int {
		if block[i] != i {
			block[i] = root(block[i])
		}
		return block[i]
	}
	for i, a := range ls {
		for j, b := range ls[:i] {
			small, large := min(a.box.H, b.box.H), max(a.box.H, b.box.H)
			across := max(a.box.X, b.box.X) - min(a.box.X+a.box.W, b.box.X+b.box.W)
			down := max(a.box.Y, b.box.Y) - min(a.box.Y+a.box.H, b.box.Y+b.box.H)
			if large < small*1.8 && across < small*1.5 && down < small*1.2 {
				block[root(i)] = root(j)
			}
		}
	}
	blocks := map[int]ui.Rect{}
	for i, l := range ls {
		blocks[root(i)] = union(blocks[root(i)], l.box)
	}

	t := &textLayout{}
	for i, l := range ls {
		b := blocks[root(i)]
		l.left, l.right = b.X, b.X+b.W
		l.first = len(t.words)
		for _, word := range l.words {
			word.line = i
			t.words = append(t.words, word)
		}
		l.last = len(t.words) - 1
		t.lines = append(t.lines, l.layoutLine)
	}
	return t
}

func union(a, b ui.Rect) ui.Rect {
	if a.W == 0 && a.H == 0 {
		return b
	}
	x, y := min(a.X, b.X), min(a.Y, b.Y)
	return ui.Rect{X: x, Y: y, W: max(a.X+a.W, b.X+b.W) - x, H: max(a.Y+a.H, b.Y+b.H) - y}
}

// lineAt returns the line at p, or -1. The gaps between its words are in it.
func (t *textLayout) lineAt(p ui.Point) int {
	for i, l := range t.lines {
		if p.X >= l.box.X && p.X <= l.box.X+l.box.W && p.Y >= l.box.Y && p.Y <= l.box.Y+l.box.H {
			return i
		}
	}
	return -1
}

// wordAt returns the word at p, or the nearest in the line there, or -1 off
// the text.
func (t *textLayout) wordAt(p ui.Point) int {
	if i := t.lineAt(p); i >= 0 {
		return t.wordInLine(i, p.X)
	}
	return -1
}

// nearest returns the word nearest p, -1 only where there is no text. A
// line level with p is nearer than one above or below.
func (t *textLayout) nearest(p ui.Point) int {
	best, least := -1, float32(0)
	for i, l := range t.lines {
		d := outside(p.X, l.box.X, l.box.W) + 3*outside(p.Y, l.box.Y, l.box.H)
		if best < 0 || d < least {
			best, least = i, d
		}
	}
	if best < 0 {
		return -1
	}
	return t.wordInLine(best, p.X)
}

func (t *textLayout) wordInLine(line int, x float32) int {
	l := t.lines[line]
	best := l.first
	for i := l.first; i <= l.last; i++ {
		if outside(x, t.words[i].box.X, t.words[i].box.W) < outside(x, t.words[best].box.X, t.words[best].box.W) {
			best = i
		}
	}
	return best
}

// outside is how far v is from the span of size from start, 0 inside it.
func outside(v, start, size float32) float32 { return max(start-v, v-start-size, 0) }

// textRun is the words selected in a line.
type textRun struct{ line, first, last int }

// selected returns what a selection from word a to word b takes: the text
// between them in reading order, but only in the columns they are in, so
// that it leaves out a sidebar or a window beside them.
func (t *textLayout) selected(a, b int) []textRun {
	if a < 0 || b < 0 {
		return nil
	}
	a, b = min(a, b), max(a, b)
	from, to := t.words[a].line, t.words[b].line
	left := min(t.lines[from].left, t.lines[to].left)
	right := max(t.lines[from].right, t.lines[to].right)
	var runs []textRun
	for i := from; i <= to; i++ {
		l := t.lines[i]
		if x := l.box.X + l.box.W/2; x < left || x > right {
			continue
		}
		runs = append(runs, textRun{i, max(l.first, a), min(l.last, b)})
	}
	return runs
}

// text is the text of runs, with a line for each row.
func (t *textLayout) text(runs []textRun) string {
	var sb strings.Builder
	for i, r := range runs {
		if i > 0 {
			if t.lines[r.line].row == t.lines[runs[i-1].line].row {
				sb.WriteByte(' ')
			} else {
				sb.WriteByte('\n')
			}
		}
		for j := r.first; j <= r.last; j++ {
			if j > r.first {
				sb.WriteByte(' ')
			}
			sb.WriteString(t.words[j].text)
		}
	}
	return sb.String()
}

// box is where a run is.
func (t *textLayout) box(r textRun) ui.Rect {
	return union(t.words[r.first].box, t.words[r.last].box)
}
