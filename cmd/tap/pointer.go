package main

import (
	"github.com/hajimehoshi/ebiten/v2"

	"good-winrm/good_vnc"
)

// pointer sends the local mouse to the remote desktop while it's grabbed.
// Grabbed, ebiten's cursor position stops being a spot in the window and
// just counts movement, so the remote position is kept here and the
// movement added to it, scaled from screen pixels to remote ones.
type pointer struct {
	x, y       int     // on the remote screen, as last sent
	fx, fy     float64 // the same, keeping movement smaller than a pixel
	rawX, rawY int     // ebiten's cursor position last frame
	buttons    uint8
	// ignoreLeft is set while the click that grabbed the mouse is still
	// held, so it isn't sent as a click
	ignoreLeft bool
	// Scrolling not sent yet, since touchpads scroll in fractions of a step
	wheelX, wheelY float64
}

// start begins sending from x, y on the remote screen.
func (p *pointer) start(conn *good_vnc.VncConnection, x, y float64) error {
	p.rawX, p.rawY = ebiten.CursorPosition()
	p.fx = clamp(x, 0, float64(conn.Width-1))
	p.fy = clamp(y, 0, float64(conn.Height-1))
	p.x, p.y = int(p.fx), int(p.fy)
	p.buttons = 0
	p.ignoreLeft = true
	p.wheelX, p.wheelY = 0, 0
	return conn.SendPointer(p.x, p.y, p.buttons)
}

// stop lets go of any buttons still held, so none are stuck down remotely.
func (p *pointer) stop(conn *good_vnc.VncConnection) error {
	if p.buttons == 0 {
		return nil
	}
	p.buttons = 0
	return conn.SendPointer(p.x, p.y, p.buttons)
}

// update sends whatever the mouse did this frame. scale is screen pixels
// per remote pixel, so the remote mouse keeps up with the local one.
func (p *pointer) update(conn *good_vnc.VncConnection, scale float64) error {
	rawX, rawY := ebiten.CursorPosition()
	p.fx = clamp(p.fx+float64(rawX-p.rawX)/scale, 0, float64(conn.Width-1))
	p.fy = clamp(p.fy+float64(rawY-p.rawY)/scale, 0, float64(conn.Height-1))
	p.rawX, p.rawY = rawX, rawY
	x, y := int(p.fx), int(p.fy)

	if p.ignoreLeft && !ebiten.IsMouseButtonPressed(ebiten.MouseButtonLeft) {
		p.ignoreLeft = false
	}
	var buttons uint8
	if !p.ignoreLeft && ebiten.IsMouseButtonPressed(ebiten.MouseButtonLeft) {
		buttons |= good_vnc.ButtonLeft
	}
	if ebiten.IsMouseButtonPressed(ebiten.MouseButtonMiddle) {
		buttons |= good_vnc.ButtonMiddle
	}
	if ebiten.IsMouseButtonPressed(ebiten.MouseButtonRight) {
		buttons |= good_vnc.ButtonRight
	}

	if x != p.x || y != p.y || buttons != p.buttons {
		p.x, p.y, p.buttons = x, y, buttons
		if err := conn.SendPointer(x, y, buttons); err != nil {
			return err
		}
	}

	// Positive is up and left, like moving the content down and right
	wheelX, wheelY := ebiten.Wheel()
	p.wheelX += wheelX
	p.wheelY += wheelY
	for ; p.wheelY >= 1; p.wheelY-- {
		if err := p.scroll(conn, good_vnc.WheelUp); err != nil {
			return err
		}
	}
	for ; p.wheelY <= -1; p.wheelY++ {
		if err := p.scroll(conn, good_vnc.WheelDown); err != nil {
			return err
		}
	}
	for ; p.wheelX >= 1; p.wheelX-- {
		if err := p.scroll(conn, good_vnc.WheelLeft); err != nil {
			return err
		}
	}
	for ; p.wheelX <= -1; p.wheelX++ {
		if err := p.scroll(conn, good_vnc.WheelRight); err != nil {
			return err
		}
	}
	return nil
}

// scroll is a press and release of a wheel button, one step.
func (p *pointer) scroll(conn *good_vnc.VncConnection, wheel uint8) error {
	if err := conn.SendPointer(p.x, p.y, p.buttons|wheel); err != nil {
		return err
	}
	return conn.SendPointer(p.x, p.y, p.buttons)
}

func clamp(v, lo, hi float64) float64 {
	return max(lo, min(v, hi))
}
