package main

import (
	"fmt"
	"image/color"
	"time"

	"github.com/hajimehoshi/ebiten/v2"

	"good-winrm/good_vnc"
)

// viewer is the window showing a VNC desktop. Nothing is drawn from the
// server yet, so it's a blank screen the size of the desktop.
type viewer struct {
	conn     *good_vnc.VncConnection
	pixels   []byte
	lasttime int64
}

const (
	FPS   = 60
	Delay = 1000 / FPS
)

func (v *viewer) Update() error {
	now := time.Now().UnixMilli()
	if now-v.lasttime < Delay {
		return nil
	}

	if err := v.conn.RequestUpdate(false); err != nil {
		return err
	}
	rects, err := v.conn.ReadUpdate()
	if err != nil {
		return err
	}

	// Copy each rectangle into the screen a row at a time, since a row of the
	// rectangle is only part of a row of the screen
	const bytesPerPixel = 4
	stride := v.conn.Width * bytesPerPixel
	for _, rect := range rects {
		rowLen := rect.Width * bytesPerPixel
		for row := 0; row < rect.Height; row++ {
			src := rect.Pixels[row*rowLen : (row+1)*rowLen]
			start := (rect.Y+row)*stride + rect.X*bytesPerPixel
			dst := v.pixels[start : start+rowLen]
			copy(dst, src)
			// The 4th byte is unused padding in rgbx, but ebiten reads it as
			// alpha, so make every pixel opaque
			for i := 3; i < rowLen; i += bytesPerPixel {
				dst[i] = 0xff
			}
		}
	}

	return nil
}

func (v *viewer) Draw(screen *ebiten.Image) {
	screen.WritePixels(v.pixels)
	timesince := time.Now().UnixMilli() - v.lasttime
	var clr color.Color
	switch {
	case timesince < Delay:
		clr = color.RGBA{0, 255, 0, 0}
	case timesince < Delay*2:
		clr = color.RGBA{255, 255, 0, 0}
	default:
		clr = color.RGBA{255, 0, 0, 0}
	}
	for x := 0; x < 8; x++ {
		for y := 0; y < 8; y++ {
			screen.Set(x, y, clr)
		}
	}

	v.lasttime = time.Now().UnixMilli()
}

// Layout keeps the screen at the desktop's size, so ebiten scales it to
// whatever size the window is, keeping its shape.
func (v *viewer) Layout(outsideWidth, outsideHeight int) (int, int) {
	return v.conn.Width, v.conn.Height
}

// runViewer shows conn in a window until it's closed. Like all ebiten
// windows, it has to run on the main goroutine.
func runViewer(conn *good_vnc.VncConnection) error {
	width, height := fitWindow(conn.Width, conn.Height)
	ebiten.SetWindowSize(width, height)
	title := conn.Name
	if title == "" {
		title = "VNC"
	}
	ebiten.SetWindowTitle(fmt.Sprintf("%s - tap", title))
	ebiten.SetWindowResizingMode(ebiten.WindowResizingModeEnabled)
	return ebiten.RunGame(&viewer{
		conn: conn,
		// The whole screen, which rectangles are copied into as they come
		pixels: make([]byte, conn.Width*conn.Height*4),
	})
}

// fitWindow shrinks width x height to fit on the monitor, keeping its shape,
// since remote desktops are often as big as the local one.
func fitWindow(width, height int) (int, int) {
	m := ebiten.Monitor()
	if m == nil {
		return width, height
	}
	mw, mh := m.Size()
	// Leave room for the title bar, dock and taskbar
	maxW, maxH := mw*9/10, mh*9/10
	if maxW <= 0 || maxH <= 0 || (width <= maxW && height <= maxH) {
		return width, height
	}
	scale := min(float64(maxW)/float64(width), float64(maxH)/float64(height))
	return int(float64(width) * scale), int(float64(height) * scale)
}
