package main

import (
	"github.com/hajimehoshi/ebiten/v2"

	"good-winrm/good_vnc"
)

// pointer sends the local mouse to the remote desktop. Normally the remote
// mouse goes wherever the local one is over the desktop. Locked, ebiten's
// cursor position stops being a spot in the window and just counts
// movement, so the movement is added to where the remote mouse was.
type pointer struct {
	x, y       int     // on the remote screen, as last sent
	fx, fy     float64 // the same, keeping locked movement smaller than a pixel
	rawX, rawY int     // ebiten's cursor position last frame, when locked
	buttons    uint8
	// ignoreLeft is set while a click that wasn't for the remote desktop,
	// like one on the menu bar, is still held
	ignoreLeft bool
	// Scrolling not sent yet, since touchpads scroll in fractions of a step
	wheelX, wheelY float64
}

// lock starts counting movement from where the remote mouse is.
func (p *pointer) lock() {
	p.rawX, p.rawY = ebiten.CursorPosition()
	p.fx, p.fy = float64(p.x), float64(p.y)
}

// stop lets go of any buttons still held, so none are stuck down remotely.
func (p *pointer) stop(conn *good_vnc.VncConnection) error {
	p.wheelX, p.wheelY = 0, 0
	if p.buttons == 0 {
		return nil
	}
	p.buttons = 0
	return conn.SendPointer(p.x, p.y, p.buttons)
}

// update sends whatever the mouse did this frame. desktop is where the
// desktop is drawn, scale is screen pixels per remote pixel, and over is
// whether the mouse is over the desktop, rather than the menu bar or the
// border around it. Locked, it's always over.
func (p *pointer) update(conn *good_vnc.VncConnection, desktop box, scale float64, locked, over bool) error {
	rawX, rawY := ebiten.CursorPosition()
	if locked {
		// Scaled so the remote mouse keeps up with the local one
		p.fx += float64(rawX-p.rawX) / scale
		p.fy += float64(rawY-p.rawY) / scale
		p.rawX, p.rawY = rawX, rawY
	} else {
		p.fx = (float64(rawX) - desktop.x) / scale
		p.fy = (float64(rawY) - desktop.y) / scale
	}
	p.fx = clamp(p.fx, 0, float64(conn.Width-1))
	p.fy = clamp(p.fy, 0, float64(conn.Height-1))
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
	if !over {
		// Off the desktop, buttons can only be held from a drag that
		// started on it, which keeps going at the edge
		buttons &= p.buttons
		if buttons == 0 && p.buttons == 0 {
			return nil
		}
	}

	if x != p.x || y != p.y || buttons != p.buttons {
		p.x, p.y, p.buttons = x, y, buttons
		if err := conn.SendPointer(x, y, buttons); err != nil {
			return err
		}
	}
	if !over {
		return nil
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
