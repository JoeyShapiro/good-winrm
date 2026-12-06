package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"sync/atomic"

	"golang.design/x/clipboard"

	"good-winrm/good_vnc"
)

// sharedClipboard shares text between the local and remote clipboards.
// What's copied on the remote comes straight over. What's copied locally
// is only sent when the window is clicked into, so the remote doesn't see
// everything copied while working in other apps.
type sharedClipboard struct {
	ok bool // false if there's no local clipboard to share
	// changed is set whenever the local clipboard changes, so a click only
	// looks at it, and warns about it, once per copy
	changed atomic.Bool
	// last is the text last shared either way, so it isn't sent back
	last string
}

func newSharedClipboard() *sharedClipboard {
	s := &sharedClipboard{}
	if err := clipboard.Init(); err != nil {
		fmt.Fprintf(os.Stderr, "The clipboard won't be shared: %v\n", err)
		return s
	}
	s.ok = true
	// Whatever was copied before connecting counts as new
	s.changed.Store(true)
	go func() {
		for range clipboard.Watch(context.Background()) {
			s.changed.Store(true)
		}
	}()
	return s
}

// fromRemote puts text copied on the remote desktop on the local clipboard.
func (s *sharedClipboard) fromRemote(conn *good_vnc.VncConnection) {
	text, ok := conn.Clipboard()
	if !ok || !s.ok {
		return
	}
	s.last = text
	if _, err := clipboard.Write(context.Background(), clipboard.FmtText, []byte(text)); err != nil {
		fmt.Fprintf(os.Stderr, "Couldn't copy the remote clipboard: %v\n", err)
	}
}

// toRemote sends the local clipboard to the remote desktop, if something
// new was copied. What can't be sent is explained on the terminal.
func (s *sharedClipboard) toRemote(conn *good_vnc.VncConnection) error {
	if !s.ok || !s.changed.Swap(false) {
		return nil
	}
	ctx := context.Background()
	formats, _ := clipboard.Formats(ctx)
	if !slices.Contains(formats, clipboard.FmtText) {
		if len(formats) > 0 {
			fmt.Fprintf(os.Stderr, "Clipboard not sent: it has %s, and VNC can only share text\n", describeFormats(formats))
		}
		return nil
	}
	b, err := clipboard.Read(ctx, clipboard.FmtText)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Couldn't read the clipboard: %v\n", err)
		return nil
	}
	text := string(b)
	if text == s.last {
		return nil
	}
	s.last = text

	// Passwords are sent like any text, since pasting one into the remote
	// is a common reason to copy it.
	// TODO: maybe an option to skip what clipboard.Sensitive marks as a
	// password, or to clear it from the remote clipboard after a paste.
	err = conn.SendClipboard(text)
	var unsupported *good_vnc.UnsupportedCharError
	if errors.As(err, &unsupported) {
		fmt.Fprintf(os.Stderr, "Clipboard not sent: %v\n", err)
		return nil
	}
	return err
}

// describeFormats names what's on the clipboard for people.
func describeFormats(formats []clipboard.Format) string {
	names := make([]string, len(formats))
	for i, f := range formats {
		switch f {
		case clipboard.FmtImage:
			names[i] = "an image"
		case clipboard.FmtFiles:
			names[i] = "files"
		default:
			names[i] = f.MIME()
		}
	}
	return strings.Join(names, " and ")
}
