package good_vnc

import (
	"errors"
	"fmt"
	"io"
	"net"
	"time"

	"good-winrm/connection"
)

// Options changes how a VncConnection behaves. A nil *Options means the
// defaults.
type Options struct {
	// UpdateInterval is the least time between asking the server for screen
	// updates, which caps the frame rate. 0 means a 60th of a second.
	UpdateInterval time.Duration
}

const defaultUpdateInterval = time.Second / 60

// newScreen makes the screen opaque black until the first update.
func newScreen(width, height int) []byte {
	pixels := make([]byte, width*height*bytesPerPixel)
	for i := 3; i < len(pixels); i += bytesPerPixel {
		pixels[i] = 0xff
	}
	return pixels
}

// IsDirty reports whether the screen changed since Pixels last copied it.
func (c *VncConnection) IsDirty() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.dirty
}

// Pixels copies the screen into dst, which must be Width*Height*4 bytes. The
// pixels are RGBA, a row at a time, and always opaque.
func (c *VncConnection) Pixels(dst []byte) {
	c.mu.Lock()
	defer c.mu.Unlock()
	copy(dst, c.pixels)
	c.dirty = false
}

// Err is why the screen stopped updating, or nil while it still is. A lost
// connection, or the server ending it, wraps connection.ErrDisconnected.
func (c *VncConnection) Err() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.err
}

// updateLoop keeps the screen up to date until the connection fails. It's
// the only thing that reads or writes the connection once logged in.
func (c *VncConnection) updateLoop(interval time.Duration) {
	// The whole screen first, then only what changes
	incremental := false
	for {
		requested := time.Now()
		if err := c.requestUpdate(incremental); err != nil {
			c.stop(err)
			return
		}
		rects, err := c.readUpdate()
		if err != nil {
			c.stop(err)
			return
		}
		c.apply(rects)
		incremental = true
		time.Sleep(time.Until(requested.Add(interval)))
	}
}

// apply copies each rectangle into the screen a row at a time, since a row
// of the rectangle is only part of a row of the screen.
func (c *VncConnection) apply(rects []rect) {
	c.mu.Lock()
	defer c.mu.Unlock()
	stride := c.Width * bytesPerPixel
	for _, r := range rects {
		rowLen := r.Width * bytesPerPixel
		for row := 0; row < r.Height; row++ {
			src := r.Pixels[row*rowLen : (row+1)*rowLen]
			start := (r.Y+row)*stride + r.X*bytesPerPixel
			dst := c.pixels[start : start+rowLen]
			copy(dst, src)
			// The 4th byte is unused in rgbx, but it's alpha in RGBA
			for i := 3; i < rowLen; i += bytesPerPixel {
				dst[i] = 0xff
			}
		}
	}
	if len(rects) > 0 {
		c.dirty = true
	}
}

func (c *VncConnection) stop(err error) {
	var netErr net.Error
	switch {
	case errors.Is(err, io.EOF), errors.Is(err, io.ErrUnexpectedEOF):
		err = fmt.Errorf("%w: server closed the connection", connection.ErrDisconnected)
	case errors.Is(err, net.ErrClosed):
		// Close was called, so nobody is waiting on this
	case errors.As(err, &netErr):
		err = fmt.Errorf("%w: %w", connection.ErrDisconnected, err)
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.err = err
}
