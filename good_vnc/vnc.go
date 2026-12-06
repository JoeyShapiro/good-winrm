// Package good_vnc speaks RFB, the protocol VNC uses (RFC 6143). So far it
// does the handshake: agreeing on a version, logging in, and reading the
// desktop's size, pixel format and name. Then it keeps a copy of the screen
// up to date in the background, from updates in the Raw encoding.
package good_vnc

import (
	"crypto/des"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math/bits"
	"net"
	"strconv"
	"sync"
	"time"

	"good-winrm/connection"
)

// Security types offered by the server.
const (
	securityInvalid = 0
	securityNone    = 1
	securityVncAuth = 2
)

// handshakeTimeout stops a port that isn't VNC from hanging the connect.
const handshakeTimeout = 10 * time.Second

// PixelFormat is how the server packs a pixel into bytes.
type PixelFormat struct {
	BitsPerPixel uint8
	Depth        uint8
	BigEndian    bool
	TrueColor    bool // if false, pixels index a color map
	RedMax       uint16
	GreenMax     uint16
	BlueMax      uint16
	RedShift     uint8
	GreenShift   uint8
	BlueShift    uint8
}

// VncConnection is a logged in RFB session.
type VncConnection struct {
	conn  net.Conn
	minor int // protocol version 3.minor

	Width, Height int
	Format        PixelFormat
	Name          string // the desktop's name

	// Held while sending a message once updateLoop is running
	writeMu sync.Mutex

	// Kept up to date by updateLoop
	mu           sync.Mutex
	pixels       []byte
	dirty        bool
	err          error
	clipboard    string // text last copied on the remote
	clipboardNew bool   // whether Clipboard hasn't returned it yet
}

// NewVnc connects, logs in, and keeps the screen up to date in the
// background. password is only called if the server asks for one, since many
// VNC servers don't.
func NewVnc(host string, port int, password func() (string, error), opts *Options) (*VncConnection, error) {
	if opts == nil {
		opts = &Options{}
	}
	interval := opts.UpdateInterval
	if interval == 0 {
		interval = defaultUpdateInterval
	}

	conn, err := net.DialTimeout("tcp", net.JoinHostPort(host, strconv.Itoa(port)), handshakeTimeout)
	if err != nil {
		return nil, err
	}
	c := &VncConnection{conn: conn}
	conn.SetDeadline(time.Now().Add(handshakeTimeout))
	if err := c.handshake(password); err != nil {
		conn.Close()
		return nil, err
	}
	conn.SetDeadline(time.Time{})

	c.pixels = newScreen(c.Width, c.Height)
	go c.updateLoop(interval)
	return c, nil
}

func (c *VncConnection) Close() error {
	return c.conn.Close()
}

func (c *VncConnection) handshake(password func() (string, error)) error {
	if err := c.negotiateVersion(); err != nil {
		return err
	}
	if err := c.negotiateSecurity(password); err != nil {
		return err
	}

	// ClientInit: 1 asks the server to keep other viewers connected
	if _, err := c.conn.Write([]byte{1}); err != nil {
		return err
	}
	if err := c.readServerInit(); err != nil {
		return err
	}
	return c.setup()
}

// negotiateVersion reads the server's "RFB 003.00x\n" and answers with the
// newest version both sides speak.
func (c *VncConnection) negotiateVersion() error {
	var version [12]byte
	if _, err := io.ReadFull(c.conn, version[:]); err != nil {
		return fmt.Errorf("reading version: %w", err)
	}
	var major, minor int
	if _, err := fmt.Sscanf(string(version[:]), "RFB %03d.%03d\n", &major, &minor); err != nil {
		return fmt.Errorf("not a VNC server (got %q)", version)
	}
	if major != 3 || minor < 3 {
		return fmt.Errorf("unsupported RFB version %d.%d", major, minor)
	}
	// 3.4 and 3.6 were never real, and macOS says 3.889, which is 3.8
	switch {
	case minor >= 8:
		c.minor = 8
	case minor == 7:
		c.minor = 7
	default:
		c.minor = 3
	}
	_, err := fmt.Fprintf(c.conn, "RFB 003.%03d\n", c.minor)
	return err
}

func (c *VncConnection) negotiateSecurity(password func() (string, error)) error {
	var security byte
	if c.minor == 3 {
		// 3.3 servers pick the type themselves
		var chosen uint32
		if err := binary.Read(c.conn, binary.BigEndian, &chosen); err != nil {
			return err
		}
		if chosen == securityInvalid {
			return c.readFailure("connection refused")
		}
		security = byte(chosen)
	} else {
		var count [1]byte
		if _, err := io.ReadFull(c.conn, count[:]); err != nil {
			return err
		}
		if count[0] == 0 {
			return c.readFailure("connection refused")
		}
		offered := make([]byte, count[0])
		if _, err := io.ReadFull(c.conn, offered); err != nil {
			return err
		}
		var err error
		if security, err = pickSecurity(offered); err != nil {
			return err
		}
		if _, err := c.conn.Write([]byte{security}); err != nil {
			return err
		}
	}

	switch security {
	case securityNone:
		// Only 3.8 sends a result for no security
		if c.minor < 8 {
			return nil
		}
	case securityVncAuth:
		if err := c.vncAuth(password); err != nil {
			return err
		}
	default:
		return fmt.Errorf("server requires security type %d: %w", security, errors.ErrUnsupported)
	}
	return c.readSecurityResult()
}

// pickSecurity prefers no security over the VNC password, since asking for
// a password nobody needs would be confusing.
func pickSecurity(offered []byte) (byte, error) {
	for _, want := range []byte{securityNone, securityVncAuth} {
		for _, t := range offered {
			if t == want {
				return t, nil
			}
		}
	}
	return 0, fmt.Errorf("server only offers security types %v: %w", offered, errors.ErrUnsupported)
}

// vncAuth answers the server's 16 byte challenge by encrypting it with DES,
// keyed with the password. Only the first 8 characters of the password count.
func (c *VncConnection) vncAuth(password func() (string, error)) error {
	var challenge [16]byte
	if _, err := io.ReadFull(c.conn, challenge[:]); err != nil {
		return err
	}
	if password == nil {
		return fmt.Errorf("server wants a password: %w", connection.ErrUnauthorized)
	}
	// Prompting can take longer than the handshake timeout
	c.conn.SetDeadline(time.Time{})
	pw, err := password()
	if err != nil {
		return err
	}
	c.conn.SetDeadline(time.Now().Add(handshakeTimeout))

	cipher, err := des.NewCipher(vncKey(pw))
	if err != nil {
		return err
	}
	var response [16]byte
	cipher.Encrypt(response[:8], challenge[:8])
	cipher.Encrypt(response[8:], challenge[8:])
	_, err = c.conn.Write(response[:])
	return err
}

// vncKey makes the DES key from the password: padded or cut to 8 bytes, with
// each byte's bits reversed, a quirk from the original VNC code.
func vncKey(password string) []byte {
	key := make([]byte, 8)
	copy(key, password)
	for i, b := range key {
		key[i] = bits.Reverse8(b)
	}
	return key
}

func (c *VncConnection) readSecurityResult() error {
	var result uint32
	if err := binary.Read(c.conn, binary.BigEndian, &result); err != nil {
		return err
	}
	if result == 0 {
		return nil
	}
	// Before 3.8 there's no reason given
	if c.minor < 8 {
		return connection.ErrUnauthorized
	}
	return fmt.Errorf("%w: %w", connection.ErrUnauthorized, c.readFailure("login failed"))
}

// readFailure reads the reason string the server sends when it gives up.
func (c *VncConnection) readFailure(fallback string) error {
	reason, err := c.readString()
	if err != nil || reason == "" {
		return errors.New(fallback)
	}
	return fmt.Errorf("server says: %s", reason)
}

func (c *VncConnection) readServerInit() error {
	var init struct {
		Width, Height uint16
		BitsPerPixel  uint8
		Depth         uint8
		BigEndian     uint8
		TrueColor     uint8
		RedMax        uint16
		GreenMax      uint16
		BlueMax       uint16
		RedShift      uint8
		GreenShift    uint8
		BlueShift     uint8
		Padding       [3]byte
	}
	if err := binary.Read(c.conn, binary.BigEndian, &init); err != nil {
		return fmt.Errorf("reading server init: %w", err)
	}
	name, err := c.readString()
	if err != nil {
		return fmt.Errorf("reading desktop name: %w", err)
	}

	c.Width, c.Height = int(init.Width), int(init.Height)
	c.Format = PixelFormat{
		BitsPerPixel: init.BitsPerPixel,
		Depth:        init.Depth,
		BigEndian:    init.BigEndian != 0,
		TrueColor:    init.TrueColor != 0,
		RedMax:       init.RedMax,
		GreenMax:     init.GreenMax,
		BlueMax:      init.BlueMax,
		RedShift:     init.RedShift,
		GreenShift:   init.GreenShift,
		BlueShift:    init.BlueShift,
	}
	c.Name = name
	return nil
}

// maxString keeps a broken server from making us allocate gigabytes.
const maxString = 1 << 16

// readString reads a 4 byte length then that many bytes.
func (c *VncConnection) readString() (string, error) {
	var n uint32
	if err := binary.Read(c.conn, binary.BigEndian, &n); err != nil {
		return "", err
	}
	if n > maxString {
		return "", fmt.Errorf("string of %d bytes is too long", n)
	}
	b := make([]byte, n)
	if _, err := io.ReadFull(c.conn, b); err != nil {
		return "", err
	}
	return string(b), nil
}
