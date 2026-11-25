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
// For now this only logs in and shows what the server said about its
// desktop, since there's no viewer yet.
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

	if !term.IsTerminal(int(os.Stdin.Fd())) {
		return errors.New("stdin must be a terminal")
	}
	// VNC has no usernames, so the prompt only names the host
	ask := func() (string, error) { return prompt(fmt.Sprintf("%s's VNC password: ", host), false) }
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
	return nil
}

func vncLoginErr(host string, err error) error {
	if errors.Is(err, connection.ErrUnauthorized) {
		return fmt.Errorf("%s: %w", host, err)
	}
	return err
}
