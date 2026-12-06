package good_vnc

import (
	"encoding/binary"
	"fmt"
	"io"
	"strings"
)

// msgClientCutText sends the clipboard (RFC 6143 7.5.6). The server's is
// msgServerCutText.
const msgClientCutText = 6

// maxClipboard stops a broken server making us allocate gigabytes. Longer
// text from the server is dropped.
const maxClipboard = 16 << 20

// Clipboard returns text copied on the remote desktop, if any was copied
// since the last call.
func (c *VncConnection) Clipboard() (string, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	text, ok := c.clipboard, c.clipboardNew
	c.clipboardNew = false
	return text, ok
}

// SendClipboard puts text on the remote desktop's clipboard. VNC only
// carries Latin-1, so if text has anything else, nothing is sent and the
// error is an *UnsupportedCharError saying where.
func (c *VncConnection) SendClipboard(text string) error {
	// The protocol separates lines with just \n
	text = strings.ReplaceAll(text, "\r\n", "\n")
	latin1, err := toLatin1(text)
	if err != nil {
		return err
	}
	msg := []byte{msgClientCutText, 0, 0, 0} // 3 bytes of padding
	msg = binary.BigEndian.AppendUint32(msg, uint32(len(latin1)))
	msg = append(msg, latin1...)
	return c.write(msg)
}

// UnsupportedCharError is clipboard text with characters that aren't
// Latin-1, which is all VNC's clipboard can carry.
type UnsupportedCharError struct {
	Char rune
	// Line and Column are where Char is, counting from 1, with Column
	// counting characters rather than bytes
	Line, Column int
	// Count is how many characters can't be sent, Char included
	Count int
}

func (e *UnsupportedCharError) Error() string {
	s := fmt.Sprintf("%q (U+%04X) at line %d, column %d isn't Latin-1, the only text VNC can share",
		e.Char, e.Char, e.Line, e.Column)
	switch e.Count {
	case 1:
	case 2:
		s += ", and neither is 1 more character"
	default:
		s += fmt.Sprintf(", and neither are %d more characters", e.Count-1)
	}
	return s
}

// toLatin1 converts text, failing on the first character that doesn't fit
// but counting all of them.
func toLatin1(text string) ([]byte, error) {
	out := make([]byte, 0, len(text))
	var bad *UnsupportedCharError
	line, column := 1, 0
	for _, r := range text {
		column++
		if r > 0xff {
			// Invalid UTF-8 comes out as U+FFFD, so it lands here too
			if bad == nil {
				bad = &UnsupportedCharError{Char: r, Line: line, Column: column}
			}
			bad.Count++
		} else {
			out = append(out, byte(r))
		}
		if r == '\n' {
			line, column = line+1, 0
		}
	}
	if bad != nil {
		return nil, bad
	}
	return out, nil
}

// readCutText reads text copied on the remote desktop, for Clipboard.
func (c *VncConnection) readCutText() error {
	var header struct {
		Padding [3]byte
		Length  uint32
	}
	if err := binary.Read(c.conn, binary.BigEndian, &header); err != nil {
		return err
	}
	if header.Length > maxClipboard {
		_, err := io.CopyN(io.Discard, c.conn, int64(header.Length))
		return err
	}
	latin1 := make([]byte, header.Length)
	if _, err := io.ReadFull(c.conn, latin1); err != nil {
		return err
	}

	// Each Latin-1 byte is the Unicode character of the same number
	runes := make([]rune, len(latin1))
	for i, b := range latin1 {
		runes[i] = rune(b)
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.clipboard, c.clipboardNew = string(runes), true
	return nil
}
