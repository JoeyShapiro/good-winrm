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
	desktop  *ebiten.Image // pixels, to be drawn scaled under the menu bar
	lasttime int64
	menu     *menuBar
	// The screen's size in device pixels, from Layout
	screenWidth, screenHeight int
	// grabbed is whether the mouse is locked into the window, like qemu,
	// and so sent to the remote desktop
	grabbed  bool
	pointer  pointer
	keyboard keyboard
	clip     *sharedClipboard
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
	v.clip.fromRemote(v.conn)

	switch {
	case !v.grabbed && inpututil.IsMouseButtonJustPressed(ebiten.MouseButtonLeft):
		x, y := ebiten.CursorPosition()
		if v.menu.click(float64(x), float64(y)) {
			return nil
		}
		return v.grab(true)
	case v.grabbed && releasePressed():
		return v.grab(false)
	case v.grabbed && !ebiten.IsFocused():
		// Switching apps some other way shouldn't leave the mouse stuck
		return v.grab(false)
	case v.grabbed:
		_, scale := v.desktopBox()
		if err := v.pointer.update(v.conn, scale); err != nil {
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
		// Clicking in is when what was copied locally is wanted remotely
		if err := v.clip.toRemote(v.conn); err != nil {
			return err
		}
		ebiten.SetWindowTitle(fmt.Sprintf("%s - tap (%s to release mouse)", v.title, releaseKeys()))
		// Start the remote mouse where the click was on the desktop
		b, scale := v.desktopBox()
		x, y := ebiten.CursorPosition()
		return v.pointer.start(v.conn, (float64(x)-b.x)/scale, (float64(y)-b.y)/scale)
	}
	ebiten.SetCursorMode(ebiten.CursorModeVisible)
	ebiten.SetWindowTitle(fmt.Sprintf("%s - tap", v.title))
	if err := v.keyboard.stop(v.conn); err != nil {
		return err
	}
	return v.pointer.stop(v.conn)
}

func (v *viewer) Draw(screen *ebiten.Image) {
	// Around the desktop, when the window isn't its shape
	screen.Fill(color.Gray{0x20})

	v.desktop.WritePixels(v.pixels)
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
			v.desktop.Set(x, y, clr)
		}
	}

	b, scale := v.desktopBox()
	op := &ebiten.DrawImageOptions{Filter: ebiten.FilterLinear}
	op.GeoM.Scale(scale, scale)
	op.GeoM.Translate(b.x, b.y)
	screen.DrawImage(v.desktop, op)

	// The grabbed mouse is hidden, so it shouldn't light up the menu
	mouseX, mouseY := -1.0, -1.0
	if !v.grabbed {
		x, y := ebiten.CursorPosition()
		mouseX, mouseY = float64(x), float64(y)
	}
	v.menu.draw(screen, mouseX, mouseY)

	v.lasttime = time.Now().UnixMilli()
}

// Layout makes the screen the window's size in device pixels, so the menu
// bar stays the same size and sharp, and the desktop is scaled to fit under
// it.
func (v *viewer) Layout(outsideWidth, outsideHeight int) (int, int) {
	scale := 1.0
	if m := ebiten.Monitor(); m != nil {
		scale = m.DeviceScaleFactor()
	}
	v.menu.setScale(scale)
	v.screenWidth = int(float64(outsideWidth) * scale)
	v.screenHeight = int(float64(outsideHeight) * scale)
	return v.screenWidth, v.screenHeight
}

// desktopBox is where the desktop is drawn: as big as fits under the menu
// bar keeping its shape, and centered. scale is screen pixels per remote
// pixel.
func (v *viewer) desktopBox() (b box, scale float64) {
	top := v.menu.height()
	areaW, areaH := float64(v.screenWidth), float64(v.screenHeight)-top
	if areaW <= 0 || areaH <= 0 {
		return box{}, 1
	}
	scale = min(areaW/float64(v.conn.Width), areaH/float64(v.conn.Height))
	w, h := float64(v.conn.Width)*scale, float64(v.conn.Height)*scale
	return box{(areaW - w) / 2, top + (areaH-h)/2, w, h}, scale
}

// runViewer shows conn in a window until it's closed. Like all ebiten
// windows, it has to run on the main goroutine.
func runViewer(conn *good_vnc.VncConnection) error {
	width, height := fitWindow(conn.Width, conn.Height)
	ebiten.SetWindowSize(width, height+menuBarHeight)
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
		pixels:  make([]byte, conn.Width*conn.Height*4),
		desktop: ebiten.NewImage(conn.Width, conn.Height),
		menu:    newMenuBar(),
		clip:    newSharedClipboard(),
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
