package main

import (
	"errors"
	"fmt"
	"os"

	"golang.org/x/term"

	"good-winrm/connection"
	"good-winrm/good_vnc"
)

// rem vnc host [--cred NAME] [--port N]
//
// Once logged in, the desktop opens in a window.
func runVnc(args []string) error {
	fs := newFlagSet("rem vnc")
	port := fs.Int("port", defaultPort("vnc"), "Port")
	credName := fs.String("cred", "", "Saved cred to log in with (only its password is used)")
	positional := parseArgs(fs, args)
	if len(positional) != 1 {
		exitUsage(fs)
	}
	return connectVnc(positional[0], *port, *credName)
}

// connectVnc logs in with the saved cred credName, or else by asking for the
// password if the server wants one.
func connectVnc(host string, port int, credName string) error {
	if credName != "" {
		cred, err := savedCred(credName)
		if err != nil {
			return err
		}
		// Retrying a saved password only risks the server locking us out
		conn, err := good_vnc.NewVnc(host, port, func() (string, error) { return cred.Password, nil })
		if err != nil {
			return vncLoginErr(host, err)
		}
		return showVnc(conn)
	}

	// VNC has no usernames, so the prompt only names the host. A terminal is
	// only needed if the server wants a password
	ask := func() (string, error) {
		if !term.IsTerminal(int(os.Stdin.Fd())) {
			return "", errors.New("the server wants a password, and stdin isn't a terminal to ask on")
		}
		return prompt(fmt.Sprintf("%s's VNC password: ", host), false)
	}
	for attempt := 1; ; attempt++ {
		conn, err := good_vnc.NewVnc(host, port, ask)
		if errors.Is(err, connection.ErrUnauthorized) && attempt < passwordAttempts {
			fmt.Fprintln(os.Stderr, "Permission denied, please try again.")
			continue
		}
		if err != nil {
			return vncLoginErr(host, err)
		}
		return showVnc(conn)
	}
}

func showVnc(conn *good_vnc.VncConnection) error {
	defer conn.Close()
	f := conn.Format
	fmt.Printf("Connected to %q: %dx%d, %d bits per pixel (depth %d)\n",
		conn.Name, conn.Width, conn.Height, f.BitsPerPixel, f.Depth)

	if err := conn.RequestUpdate(false); err != nil {
		return err
	}
	rects, err := conn.ReadUpdate()
	if err != nil {
		return err
	}
	pixels := 0
	for _, r := range rects {
		pixels += r.Width * r.Height
	}
	fmt.Printf("Got %d pixels in %d rectangles\n", pixels, len(rects))

	return runViewer(conn)
}

func vncLoginErr(host string, err error) error {
	if errors.Is(err, connection.ErrUnauthorized) {
		return fmt.Errorf("%s: %w", host, err)
	}
	return err
}
