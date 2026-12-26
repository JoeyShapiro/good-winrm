package main

import (
	"context"
	"image"
	"image/color"
	"slices"
	"strings"
	"unicode"

	"github.com/hajimehoshi/ebiten/v2"
	"github.com/hajimehoshi/ebiten/v2/inpututil"
	"github.com/hajimehoshi/ebiten/v2/text/v2"
	"github.com/hajimehoshi/ebiten/v2/vector"
	"golang.design/x/clipboard"
)

// dialog asks something, drawn over the desktop: for text, like a remote
// path or a password, or just yes or no. While it's open, nothing is sent to
// the remote.
type dialog struct {
	lines []string // the question
	hint  string   // what Enter does
	// field is whether there's text to type, and secret whether to hide it
	field, secret bool
	text          []rune
	caret         int // where typing goes, as an index into text
	// submit is given the text when Enter is pressed, and cancel is called,
	// if set, on Escape
	submit func(text string)
	cancel func()
	chars  []rune
}

// newInputDialog asks for text, starting with text.
func newInputDialog(title, hint, text string, submit func(string)) *dialog {
	d := &dialog{lines: []string{title}, hint: hint, field: true, text: []rune(text), submit: submit}
	d.caret = len(d.text)
	return d
}

// newQuestionDialog asks q, from logging in over SSH. Questions ending in
// (yes/no)? are answered with Enter or Escape instead of typing.
func newQuestionDialog(q *question) *dialog {
	text := strings.TrimRight(q.text, " \n")
	if body, ok := strings.CutSuffix(text, " (yes/no)?"); ok {
		return &dialog{
			lines:  strings.Split(body+"?", "\n"),
			hint:   "Enter for yes · Esc for no",
			submit: func(string) { q.answer <- "yes" },
			cancel: func() { q.answer <- "no" },
		}
	}
	return &dialog{
		lines:  strings.Split(text, "\n"),
		hint:   "Enter to send",
		field:  true,
		secret: !q.echo,
		submit: func(s string) { q.answer <- s },
		cancel: func() { close(q.answer) },
	}
}

// update takes this frame's typing, and reports whether the dialog is done
// with, by Enter or Escape.
func (d *dialog) update(pasteOK bool) bool {
	if inpututil.IsKeyJustPressed(ebiten.KeyEscape) {
		if d.cancel != nil {
			d.cancel()
		}
		return true
	}
	if inpututil.IsKeyJustPressed(ebiten.KeyEnter) || inpututil.IsKeyJustPressed(ebiten.KeyNumpadEnter) {
		d.submit(string(d.text))
		return true
	}
	if !d.field {
		return false
	}

	// Cmd on a Mac, Ctrl elsewhere
	command := ebiten.IsKeyPressed(ebiten.KeyControl) || ebiten.IsKeyPressed(ebiten.KeyMeta)
	if command && inpututil.IsKeyJustPressed(ebiten.KeyV) && pasteOK {
		if b, err := clipboard.Read(context.Background(), clipboard.FmtText); err == nil {
			// Only the first line, since Enter is the end
			line, _, _ := strings.Cut(string(b), "\n")
			d.insert([]rune(strings.TrimRight(line, "\r")))
		}
	}

	d.chars = ebiten.AppendInputChars(d.chars[:0])
	d.insert(slices.DeleteFunc(d.chars, func(r rune) bool { return !unicode.IsPrint(r) }))

	switch {
	case repeating(ebiten.KeyBackspace) && d.caret > 0:
		if command {
			// Like everywhere else, a whole line
			d.text = d.text[d.caret:]
			d.caret = 0
		} else {
			d.text = slices.Delete(d.text, d.caret-1, d.caret)
			d.caret--
		}
	case repeating(ebiten.KeyDelete) && d.caret < len(d.text):
		d.text = slices.Delete(d.text, d.caret, d.caret+1)
	case repeating(ebiten.KeyArrowLeft):
		d.caret = max(d.caret-1, 0)
	case repeating(ebiten.KeyArrowRight):
		d.caret = min(d.caret+1, len(d.text))
	case inpututil.IsKeyJustPressed(ebiten.KeyHome) || inpututil.IsKeyJustPressed(ebiten.KeyArrowUp):
		d.caret = 0
	case inpututil.IsKeyJustPressed(ebiten.KeyEnd) || inpututil.IsKeyJustPressed(ebiten.KeyArrowDown):
		d.caret = len(d.text)
	}
	return false
}

func (d *dialog) insert(rs []rune) {
	d.text = slices.Insert(d.text, d.caret, rs...)
	d.caret += len(rs)
}

// cleanPath trims what's often around a copied path: spaces, newlines, and
// the quotes from Windows' Copy as path.
func cleanPath(s string) string {
	s, _, _ = strings.Cut(strings.TrimSpace(s), "\n")
	s = strings.TrimSpace(s)
	if len(s) >= 2 && s[0] == '"' && s[len(s)-1] == '"' {
		s = s[1 : len(s)-1]
	}
	return s
}

// repeating is whether key was just pressed, or has been held long enough
// to repeat this frame, like typing.
func repeating(key ebiten.Key) bool {
	const delay, every = 30, 3 // in ticks, 60 a second
	d := inpututil.KeyPressDuration(key)
	return d == 1 || (d >= delay && (d-delay)%every == 0)
}

// Sizes in device-independent pixels.
const (
	dialogWidth   = 520 // at least; long lines make it wider
	dialogPadding = 16
	dialogFont    = 15
)

var (
	dialogShade  = color.RGBA{0x00, 0x00, 0x00, 0x88}
	dialogColor  = color.RGBA{0x2b, 0x2b, 0x30, 0xff}
	dialogField  = color.RGBA{0x1c, 0x1c, 0x20, 0xff}
	dialogAccent = color.RGBA{0x4c, 0x9a, 0xff, 0xff}
	dialogText   = color.RGBA{0xee, 0xee, 0xee, 0xff}
	dialogDim    = color.RGBA{0x99, 0x99, 0xa0, 0xff}
)

// draw shows the dialog in the middle of the screen. scale is device pixels
// per device-independent pixel.
func (d *dialog) draw(screen *ebiten.Image, scale float64) {
	sw, sh := float64(screen.Bounds().Dx()), float64(screen.Bounds().Dy())
	vector.FillRect(screen, 0, 0, float32(sw), float32(sh), dialogShade, false)

	face := &text.GoTextFace{Source: menuFont, Size: dialogFont * scale}
	small := &text.GoTextFace{Source: menuFont, Size: (dialogFont - 2) * scale}
	pad := dialogPadding * scale
	line := face.Metrics().HAscent + face.Metrics().HDescent
	fieldH := line + pad

	w := dialogWidth * scale
	for _, l := range d.lines {
		lw, _ := text.Measure(l, face, 0)
		w = max(w, lw+2*pad)
	}
	w = min(w, sw-2*pad)
	h := pad + float64(len(d.lines))*line + pad/2 + line + pad
	if d.field {
		h += fieldH + pad/2
	}
	b := box{(sw - w) / 2, (sh - h) / 3, w, h}
	fill(screen, b, dialogColor)

	y := b.y + pad
	for _, l := range d.lines {
		drawText(screen, l, face, b.x+pad, y, dialogText)
		y += line
	}
	y += pad / 2

	if d.field {
		f := box{b.x + pad, y, w - 2*pad, fieldH}
		fill(screen, f, dialogField)
		vector.StrokeRect(screen, float32(f.x), float32(f.y), float32(f.w), float32(f.h),
			float32(scale), dialogAccent, false)
		shown := d.text
		if d.secret {
			shown = []rune(strings.Repeat("•", len(d.text)))
		}
		// Long text scrolls left, keeping the caret in view
		before, _ := text.Measure(string(shown[:d.caret]), face, 0)
		shift := max(0, before-(f.w-pad))
		clipped := screen.SubImage(f.rect()).(*ebiten.Image)
		tx := f.x + pad/2 - shift
		ty := f.y + (fieldH-line)/2
		drawText(clipped, string(shown), face, tx, ty, dialogText)
		cx := float32(tx + before)
		vector.StrokeLine(clipped, cx, float32(ty), cx, float32(ty+line), float32(scale), dialogAccent, false)
		y += fieldH + pad/2
	}

	hint := d.hint
	if d.field {
		hint += " · Esc to cancel"
	}
	drawText(screen, hint, small, b.x+pad, y+(line-small.Metrics().HAscent)/2, dialogDim)
}

// drawStatus shows s in a small box at the bottom left.
func drawStatus(screen *ebiten.Image, s string, scale float64) {
	face := &text.GoTextFace{Source: menuFont, Size: (dialogFont - 2) * scale}
	pad := 8 * scale
	tw, th := text.Measure(s, face, 0)
	sh := float64(screen.Bounds().Dy())
	b := box{pad, sh - th - 3*pad, tw + 2*pad, th + 2*pad}
	fill(screen, b, dialogColor)
	drawText(screen, s, face, b.x+pad, b.y+pad, dialogText)
}

func (b box) rect() image.Rectangle {
	return image.Rect(int(b.x), int(b.y), int(b.x+b.w), int(b.y+b.h))
}

func fill(screen *ebiten.Image, b box, clr color.Color) {
	vector.FillRect(screen, float32(b.x), float32(b.y), float32(b.w), float32(b.h), clr, false)
}

// drawText writes s with its top left at x, y.
func drawText(screen *ebiten.Image, s string, face text.Face, x, y float64, clr color.Color) {
	op := &text.DrawOptions{}
	op.GeoM.Translate(x, y)
	op.ColorScale.ScaleWithColor(clr)
	text.Draw(screen, s, face, op)
}
