package good_vnc

import "encoding/binary"

// Client to server input message types (RFC 6143 7.5).
const (
	msgPointerEvent = 5
)

// Buttons for SendPointer, which can be combined. The wheel is buttons too,
// pressed then released once per step.
const (
	ButtonLeft   = 1 << 0
	ButtonMiddle = 1 << 1
	ButtonRight  = 1 << 2
	WheelUp      = 1 << 3
	WheelDown    = 1 << 4
	WheelLeft    = 1 << 5
	WheelRight   = 1 << 6
)

// SendPointer moves the mouse to x, y on the remote screen with buttons held
// down. A button is released by sending again without it.
func (c *VncConnection) SendPointer(x, y int, buttons uint8) error {
	msg := []byte{msgPointerEvent, buttons}
	msg = binary.BigEndian.AppendUint16(msg, uint16(x))
	msg = binary.BigEndian.AppendUint16(msg, uint16(y))
	return c.write(msg)
}

// write sends one whole message. Input comes from the caller's goroutine
// while updateLoop asks for updates, so messages mustn't interleave.
func (c *VncConnection) write(msg []byte) error {
	c.writeMu.Lock()
	defer c.writeMu.Unlock()
	_, err := c.conn.Write(msg)
	return err
}
