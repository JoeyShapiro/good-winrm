package main

import (
	"fmt"
	"image/color"
	"runtime"
	"time"

	"github.com/hajimehoshi/ebiten/v2"
	"github.com/hajimehoshi/ebiten/v2/inpututil"

	"good-winrm/good_vnc"
)

// viewer is the window showing a VNC desktop.
type viewer struct {
	conn     *good_vnc.VncConnection
	title    string
	pixels   []byte
	lasttime int64
	// grabbed is whether the mouse is locked into the window, like qemu,
	// and so sent to the remote desktop
	grabbed  bool
	pointer  pointer
	keyboard keyboard
}

const (
	FPS   = 60
	Delay = 1000 / FPS
)

func (v *viewer) Update() error {
	// Updates come in the background, so this only picks up the latest
	if err := v.conn.Err(); err != nil {
		return err
	}
	if v.conn.IsDirty() {
		v.conn.Pixels(v.pixels)
	}

	switch {
	case !v.grabbed && inpututil.IsMouseButtonJustPressed(ebiten.MouseButtonLeft):
		return v.grab(true)
	case v.grabbed && releasePressed():
		return v.grab(false)
	case v.grabbed && !ebiten.IsFocused():
		// Switching apps some other way shouldn't leave the mouse stuck
		return v.grab(false)
	case v.grabbed:
		if err := v.pointer.update(v.conn); err != nil {
			return err
		}
		return v.keyboard.update(v.conn)
	}
	return nil
}

// releaseKeys names the keys releasePressed checks for, the way the keyboard
// labels them. runtime.GOOS is a constant, so the other name is compiled out.
func releaseKeys() string {
	if runtime.GOOS == "darwin" {
		return "Ctrl+Option+G"
	}
	return "Ctrl+Alt+G"
}

// releasePressed is whether Ctrl+Alt+G was just pressed, qemu's key for
// letting go of the mouse. Alt is Option on a Mac.
func releasePressed() bool {
	return ebiten.IsKeyPressed(ebiten.KeyControl) && ebiten.IsKeyPressed(ebiten.KeyAlt) &&
		inpututil.IsKeyJustPressed(ebiten.KeyG)
}

// grab locks the mouse into the window and hides it, since the remote
// desktop draws its own, and starts sending it and the keyboard; or lets
// them go. The title
// says how to get out, since the key is easy to forget.
func (v *viewer) grab(grabbed bool) error {
	v.grabbed = grabbed
	if grabbed {
		ebiten.SetCursorMode(ebiten.CursorModeCaptured)
		ebiten.SetWindowTitle(fmt.Sprintf("%s - tap (%s to release mouse)", v.title, releaseKeys()))
		return v.pointer.start(v.conn)
	}
	ebiten.SetCursorMode(ebiten.CursorModeVisible)
	ebiten.SetWindowTitle(fmt.Sprintf("%s - tap", v.title))
	if err := v.keyboard.stop(v.conn); err != nil {
		return err
	}
	return v.pointer.stop(v.conn)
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
		conn:  conn,
		title: title,
		// A copy of the screen, taken whenever it changes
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
