package main

import (
	"bytes"
	"image/color"

	"github.com/hajimehoshi/ebiten/v2"
	"github.com/hajimehoshi/ebiten/v2/text/v2"
	"github.com/hajimehoshi/ebiten/v2/vector"
	"golang.org/x/image/font/gofont/goregular"
)

// menu is one entry on the menu bar, with a dropdown if it has items.
type menu struct {
	label string
	items []string
}

// menus are what's on the bar. None of them do anything yet.
var menus = []menu{
	{label: "Upload"},
	{label: "Download"},
	{label: "Stats"},
	{label: "Press", items: []string{"Ctrl+Alt+Del", "Ctrl+Alt+G"}},
}

// Sizes in device-independent pixels, scaled up on high-DPI screens.
const (
	menuBarHeight = 24
	menuPadding   = 10 // either side of a label
	menuFontSize  = 13
	dropdownWidth = 160
)

var (
	menuBarColor   = color.RGBA{0xf0, 0xf0, 0xf0, 0xff}
	menuTextColor  = color.RGBA{0x00, 0x00, 0x00, 0xff}
	menuHoverColor = color.RGBA{0xcc, 0xe8, 0xff, 0xff}
	dropdownColor  = color.RGBA{0xf2, 0xf2, 0xf2, 0xff}
	dropdownBorder = color.RGBA{0xcc, 0xcc, 0xcc, 0xff}
)

var menuFont = func() *text.GoTextFaceSource {
	source, err := text.NewGoTextFaceSource(bytes.NewReader(goregular.TTF))
	if err != nil {
		panic(err)
	}
	return source
}()

// menuBar is a Windows style menu bar drawn along the top of the window.
type menuBar struct {
	scale float64 // device pixels per device-independent pixel
	face  *text.GoTextFace
	open  int // the menu whose dropdown is showing, or -1
}

func newMenuBar() *menuBar {
	return &menuBar{open: -1}
}

// setScale sizes the bar for the screen, which can change when the window
// moves to another monitor.
func (m *menuBar) setScale(scale float64) {
	if m.face != nil && m.scale == scale {
		return
	}
	m.scale = scale
	m.face = &text.GoTextFace{Source: menuFont, Size: menuFontSize * scale}
}

// isOpen is whether a dropdown is showing.
func (m *menuBar) isOpen() bool {
	return m.open >= 0
}

// height is how much of the top of the screen the bar takes.
func (m *menuBar) height() float64 {
	return menuBarHeight * m.scale
}

type box struct{ x, y, w, h float64 }

func (b box) contains(x, y float64) bool {
	return x >= b.x && x < b.x+b.w && y >= b.y && y < b.y+b.h
}

// menuBox is where menu i sits on the bar.
func (m *menuBar) menuBox(i int) box {
	x := 0.0
	for j := range i + 1 {
		w, _ := text.Measure(menus[j].label, m.face, 0)
		w += 2 * menuPadding * m.scale
		if j == i {
			return box{x, 0, w, m.height()}
		}
		x += w
	}
	return box{}
}

// itemBox is where item j sits in the open dropdown.
func (m *menuBar) itemBox(j int) box {
	under := m.menuBox(m.open)
	h := m.height()
	return box{under.x, under.y + under.h + float64(j)*h, dropdownWidth * m.scale, h}
}

// click handles a click at x, y, and reports whether the menu bar used it,
// so it isn't also taken as a click on the desktop.
func (m *menuBar) click(x, y float64) bool {
	for i := range menus {
		if m.menuBox(i).contains(x, y) {
			if m.open == i || menus[i].items == nil {
				m.open = -1
			} else {
				m.open = i
			}
			return true
		}
	}
	if m.open >= 0 {
		// Clicking an item or anywhere else closes the dropdown
		m.open = -1
		return true
	}
	return false
}

func (m *menuBar) draw(screen *ebiten.Image, mouseX, mouseY float64) {
	width := float32(screen.Bounds().Dx())
	vector.FillRect(screen, 0, 0, width, float32(m.height()), menuBarColor, false)
	for i, menu := range menus {
		b := m.menuBox(i)
		if i == m.open || b.contains(mouseX, mouseY) {
			m.fillBox(screen, b, menuHoverColor)
		}
		m.drawLabel(screen, b, menu.label)
	}

	if m.open < 0 {
		return
	}
	items := menus[m.open].items
	first, last := m.itemBox(0), m.itemBox(len(items)-1)
	all := box{first.x, first.y, first.w, last.y + last.h - first.y}
	m.fillBox(screen, all, dropdownColor)
	for j, item := range items {
		b := m.itemBox(j)
		if b.contains(mouseX, mouseY) {
			m.fillBox(screen, b, menuHoverColor)
		}
		m.drawLabel(screen, b, item)
	}
	vector.StrokeRect(screen, float32(all.x), float32(all.y), float32(all.w), float32(all.h),
		float32(m.scale), dropdownBorder, false)
}

func (m *menuBar) fillBox(screen *ebiten.Image, b box, clr color.Color) {
	vector.FillRect(screen, float32(b.x), float32(b.y), float32(b.w), float32(b.h), clr, false)
}

// drawLabel writes s in b, padded on the left and centered vertically.
func (m *menuBar) drawLabel(screen *ebiten.Image, b box, s string) {
	op := &text.DrawOptions{}
	op.GeoM.Translate(b.x+menuPadding*m.scale, b.y+b.h/2)
	op.PrimaryAlign = text.AlignStart
	op.SecondaryAlign = text.AlignCenter
	op.ColorScale.ScaleWithColor(menuTextColor)
	text.Draw(screen, s, m.face, op)
}
