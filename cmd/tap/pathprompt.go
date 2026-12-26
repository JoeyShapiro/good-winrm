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

// pathPrompt asks for a path on the remote desktop, drawn over it. While
// it's open, nothing is sent to the remote.
type pathPrompt struct {
	title string // what the path is for
	hint  string // what Enter does
	text  []rune
	caret int // where typing goes, as an index into text
	// submit is given the path, trimmed, when Enter is pressed
	submit func(path string)
	chars  []rune
}

func newPathPrompt(title, hint, text string, submit func(string)) *pathPrompt {
	p := &pathPrompt{title: title, hint: hint, text: []rune(text), submit: submit}
	p.caret = len(p.text)
	return p
}

// update takes this frame's typing, and reports whether the prompt is done
// with, by Enter or Escape.
func (p *pathPrompt) update(pasteOK bool) bool {
	if inpututil.IsKeyJustPressed(ebiten.KeyEscape) {
		return true
	}
	if inpututil.IsKeyJustPressed(ebiten.KeyEnter) || inpututil.IsKeyJustPressed(ebiten.KeyNumpadEnter) {
		p.submit(cleanPath(string(p.text)))
		return true
	}

	// Cmd on a Mac, Ctrl elsewhere
	command := ebiten.IsKeyPressed(ebiten.KeyControl) || ebiten.IsKeyPressed(ebiten.KeyMeta)
	if command && inpututil.IsKeyJustPressed(ebiten.KeyV) && pasteOK {
		if b, err := clipboard.Read(context.Background(), clipboard.FmtText); err == nil {
			p.insert([]rune(cleanPath(string(b))))
		}
	}

	p.chars = ebiten.AppendInputChars(p.chars[:0])
	p.insert(slices.DeleteFunc(p.chars, func(r rune) bool { return !unicode.IsPrint(r) }))

	switch {
	case repeating(ebiten.KeyBackspace) && p.caret > 0:
		if command {
			// Like everywhere else, a whole line
			p.text = p.text[p.caret:]
			p.caret = 0
		} else {
			p.text = slices.Delete(p.text, p.caret-1, p.caret)
			p.caret--
		}
	case repeating(ebiten.KeyDelete) && p.caret < len(p.text):
		p.text = slices.Delete(p.text, p.caret, p.caret+1)
	case repeating(ebiten.KeyArrowLeft):
		p.caret = max(p.caret-1, 0)
	case repeating(ebiten.KeyArrowRight):
		p.caret = min(p.caret+1, len(p.text))
	case inpututil.IsKeyJustPressed(ebiten.KeyHome) || inpututil.IsKeyJustPressed(ebiten.KeyArrowUp):
		p.caret = 0
	case inpututil.IsKeyJustPressed(ebiten.KeyEnd) || inpututil.IsKeyJustPressed(ebiten.KeyArrowDown):
		p.caret = len(p.text)
	}
	return false
}

func (p *pathPrompt) insert(rs []rune) {
	p.text = slices.Insert(p.text, p.caret, rs...)
	p.caret += len(rs)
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
	promptWidth   = 520
	promptPadding = 16
	promptFont    = 15
)

var (
	promptShade  = color.RGBA{0x00, 0x00, 0x00, 0x88}
	promptColor  = color.RGBA{0x2b, 0x2b, 0x30, 0xff}
	promptField  = color.RGBA{0x1c, 0x1c, 0x20, 0xff}
	promptAccent = color.RGBA{0x4c, 0x9a, 0xff, 0xff}
	promptText   = color.RGBA{0xee, 0xee, 0xee, 0xff}
	promptDim    = color.RGBA{0x99, 0x99, 0xa0, 0xff}
)

// draw shows the prompt in the middle of the screen. scale is device pixels
// per device-independent pixel.
func (p *pathPrompt) draw(screen *ebiten.Image, scale float64) {
	sw, sh := float64(screen.Bounds().Dx()), float64(screen.Bounds().Dy())
	vector.FillRect(screen, 0, 0, float32(sw), float32(sh), promptShade, false)

	face := &text.GoTextFace{Source: menuFont, Size: promptFont * scale}
	small := &text.GoTextFace{Source: menuFont, Size: (promptFont - 2) * scale}
	pad := promptPadding * scale
	line := face.Metrics().HAscent + face.Metrics().HDescent
	field := line + pad

	w := min(promptWidth*scale, sw-2*pad)
	h := pad + line + pad/2 + field + pad/2 + line + pad
	b := box{(sw - w) / 2, (sh - h) / 3, w, h}
	fill(screen, b, promptColor)

	y := b.y + pad
	drawText(screen, p.title, face, b.x+pad, y, promptText)
	y += line + pad/2

	f := box{b.x + pad, y, w - 2*pad, field}
	fill(screen, f, promptField)
	vector.StrokeRect(screen, float32(f.x), float32(f.y), float32(f.w), float32(f.h),
		float32(scale), promptAccent, false)
	// Long paths scroll left, keeping the caret in view
	inner := f.w - pad
	before, _ := text.Measure(string(p.text[:p.caret]), face, 0)
	shift := max(0, before-inner)
	clipped := screen.SubImage(f.rect()).(*ebiten.Image)
	tx := f.x + pad/2 - shift
	ty := f.y + (field-line)/2
	drawText(clipped, string(p.text), face, tx, ty, promptText)
	cx := float32(tx + before)
	vector.StrokeLine(clipped, cx, float32(ty), cx, float32(ty+line), float32(scale), promptAccent, false)
	y += field + pad/2

	drawText(screen, p.hint+" · Esc to cancel", small, b.x+pad, y+(line-small.Metrics().HAscent)/2, promptDim)
}

// drawStatus shows s in a small box at the bottom left.
func drawStatus(screen *ebiten.Image, s string, scale float64) {
	face := &text.GoTextFace{Source: menuFont, Size: (promptFont - 2) * scale}
	pad := 8 * scale
	tw, th := text.Measure(s, face, 0)
	sh := float64(screen.Bounds().Dy())
	b := box{pad, sh - th - 3*pad, tw + 2*pad, th + 2*pad}
	fill(screen, b, promptColor)
	drawText(screen, s, face, b.x+pad, b.y+pad, promptText)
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
