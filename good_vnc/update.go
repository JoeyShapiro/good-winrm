package good_vnc

import (
	"encoding/binary"
	"errors"
	"fmt"
	"io"
)

// Client to server message types (RFC 6143 7.5).
const (
	msgSetPixelFormat           = 0
	msgSetEncodings             = 2
	msgFramebufferUpdateRequest = 3
)

// Server to client message types (RFC 6143 7.6).
const (
	msgFramebufferUpdate  = 0
	msgSetColorMapEntries = 1
	msgBell               = 2
	msgServerCutText      = 3
)

// Encodings (RFC 6143 7.7).
const (
	encodingRaw = 0
)

// rgbx is the pixel format asked for, whatever the server uses itself: 4
// bytes a pixel, in the order red, green, blue, then one unused. That's
// RGBA with junk alpha, which images can use almost as is.
var rgbx = PixelFormat{
	BitsPerPixel: 32,
	Depth:        24,
	BigEndian:    false,
	TrueColor:    true,
	RedMax:       255,
	GreenMax:     255,
	BlueMax:      255,
	RedShift:     0,
	GreenShift:   8,
	BlueShift:    16,
}

// bytesPerPixel goes with rgbx.
const bytesPerPixel = 4

// rect is part of the screen that changed.
type rect struct {
	X, Y, Width, Height int
	// Pixels are Width*Height pixels in rgbx, a row at a time
	Pixels []byte
}

// setup asks for the pixel format and encodings this package understands,
// so the server converts for us.
func (c *VncConnection) setup() error {
	if err := c.setPixelFormat(rgbx); err != nil {
		return err
	}
	c.Format = rgbx
	return c.setEncodings(encodingRaw)
}

func (c *VncConnection) setPixelFormat(f PixelFormat) error {
	msg := []byte{msgSetPixelFormat, 0, 0, 0} // 3 bytes of padding
	msg = append(msg, f.BitsPerPixel, f.Depth, boolByte(f.BigEndian), boolByte(f.TrueColor))
	msg = binary.BigEndian.AppendUint16(msg, f.RedMax)
	msg = binary.BigEndian.AppendUint16(msg, f.GreenMax)
	msg = binary.BigEndian.AppendUint16(msg, f.BlueMax)
	msg = append(msg, f.RedShift, f.GreenShift, f.BlueShift, 0, 0, 0)
	_, err := c.conn.Write(msg)
	return err
}

// setEncodings lists the encodings we can decode, best first. Raw is always
// allowed even if it isn't listed.
func (c *VncConnection) setEncodings(encodings ...int32) error {
	msg := []byte{msgSetEncodings, 0}
	msg = binary.BigEndian.AppendUint16(msg, uint16(len(encodings)))
	for _, e := range encodings {
		msg = binary.BigEndian.AppendUint32(msg, uint32(e))
	}
	_, err := c.conn.Write(msg)
	return err
}

// requestUpdate asks for the whole screen, or with incremental, only the
// parts that changed since the last update. The server answers when it has
// something, which for incremental can be a long time.
func (c *VncConnection) requestUpdate(incremental bool) error {
	msg := []byte{msgFramebufferUpdateRequest, boolByte(incremental)}
	msg = binary.BigEndian.AppendUint16(msg, 0) // x
	msg = binary.BigEndian.AppendUint16(msg, 0) // y
	msg = binary.BigEndian.AppendUint16(msg, uint16(c.Width))
	msg = binary.BigEndian.AppendUint16(msg, uint16(c.Height))
	_, err := c.conn.Write(msg)
	return err
}

// readUpdate waits for the server's answer to requestUpdate. Other messages
// that come first, like the bell, are skipped.
func (c *VncConnection) readUpdate() ([]rect, error) {
	for {
		var msgType [1]byte
		if _, err := io.ReadFull(c.conn, msgType[:]); err != nil {
			return nil, err
		}
		switch msgType[0] {
		case msgFramebufferUpdate:
			return c.readFramebufferUpdate()
		case msgBell:
			// Nothing follows it
		case msgServerCutText:
			if err := c.skipCutText(); err != nil {
				return nil, err
			}
		case msgSetColorMapEntries:
			// Only sent for color map formats, and rgbx is true color
			return nil, errors.New("server sent a color map despite true color being asked for")
		default:
			return nil, fmt.Errorf("unknown message type %d from server", msgType[0])
		}
	}
}

func (c *VncConnection) readFramebufferUpdate() ([]rect, error) {
	var header struct {
		Padding uint8
		Count   uint16
	}
	if err := binary.Read(c.conn, binary.BigEndian, &header); err != nil {
		return nil, err
	}

	rects := make([]rect, 0, header.Count)
	for range header.Count {
		var rh struct {
			X, Y, Width, Height uint16
			Encoding            int32
		}
		if err := binary.Read(c.conn, binary.BigEndian, &rh); err != nil {
			return nil, err
		}
		r := rect{X: int(rh.X), Y: int(rh.Y), Width: int(rh.Width), Height: int(rh.Height)}
		// Also stops a broken server making us allocate gigabytes
		if r.X+r.Width > c.Width || r.Y+r.Height > c.Height {
			return nil, fmt.Errorf("server sent a %dx%d rectangle at %d,%d, off the %dx%d screen",
				r.Width, r.Height, r.X, r.Y, c.Width, c.Height)
		}

		switch rh.Encoding {
		case encodingRaw:
			r.Pixels = make([]byte, r.Width*r.Height*bytesPerPixel)
			if _, err := io.ReadFull(c.conn, r.Pixels); err != nil {
				return nil, err
			}
		default:
			// Only encodings we listed should come, so there's no knowing
			// how long this one is to skip it
			return nil, fmt.Errorf("server sent encoding %d, which wasn't asked for", rh.Encoding)
		}
		rects = append(rects, r)
	}
	return rects, nil
}

// skipCutText reads past the server's clipboard, which isn't used yet.
func (c *VncConnection) skipCutText() error {
	var header struct {
		Padding [3]byte
		Length  uint32
	}
	if err := binary.Read(c.conn, binary.BigEndian, &header); err != nil {
		return err
	}
	_, err := io.CopyN(io.Discard, c.conn, int64(header.Length))
	return err
}

func boolByte(b bool) byte {
	if b {
		return 1
	}
	return 0
}
