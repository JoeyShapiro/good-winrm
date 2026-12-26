package main

import (
	"errors"
	"fmt"
	"os"
	"os/user"
	"strings"
	"time"

	"golang.org/x/term"

	"good-winrm/connection"
	"good-winrm/good_ssh"
	"good-winrm/good_vnc"
)

// tap vnc [user@]host [--cred NAME] [--port N] [--ssh-port N]
//
// Once logged in, the desktop opens in a window. Files are sent over SSH, as
// user, or the cred's username, with the same password as VNC.
func runVnc(args []string) error {
	fs := newFlagSet("tap vnc")
	port := fs.Int("port", defaultPort("vnc"), "Port")
	sshPort := fs.Int("ssh-port", defaultPort("ssh"), "SSH port, for sending files")
	credName := fs.String("cred", "", "Saved cred to log in with")
	positional := parseArgs(fs, args)
	if len(positional) != 1 {
		exitUsage(fs)
	}
	username, host := "", positional[0]
	if i := strings.LastIndex(host, "@"); i >= 0 {
		username, host = host[:i], host[i+1:]
		if username == "" || host == "" {
			return fmt.Errorf("invalid destination: %q", positional[0])
		}
	}
	return connectVnc(host, *port, *sshPort, username, *credName)
}

// connectVnc logs in with the saved cred credName, or else by asking for the
// password if the server wants one. Files are sent over SSH to sshPort, as
// username; VNC has no usernames.
func connectVnc(host string, port, sshPort int, username, credName string) error {
	if credName != "" {
		if username != "" {
			return errors.New("give either user@host or --cred, not both")
		}
		cred, err := savedCred(credName)
		if err != nil {
			return err
		}
		// Retrying a saved password only risks the server locking us out
		conn, err := good_vnc.NewVnc(host, port, func() (string, error) { return cred.Password, nil }, vncOptions)
		if err != nil {
			return vncLoginErr(host, err)
		}
		return showVnc(conn, sshDialer(host, sshPort, cred.Username, cred.Password))
	}

	if username == "" {
		// Like ssh, default to the local username
		u, err := user.Current()
		if err != nil {
			return err
		}
		username = u.Username
	}
	// VNC has no usernames, so the prompt only names the host. A terminal is
	// only needed if the server wants a password
	var password string
	ask := func() (string, error) {
		if !term.IsTerminal(int(os.Stdin.Fd())) {
			return "", errors.New("the server wants a password, and stdin isn't a terminal to ask on")
		}
		var err error
		password, err = prompt(fmt.Sprintf("%s's VNC password: ", host), false)
		return password, err
	}
	for attempt := 1; ; attempt++ {
		conn, err := good_vnc.NewVnc(host, port, ask, vncOptions)
		if errors.Is(err, connection.ErrUnauthorized) && attempt < passwordAttempts {
			fmt.Fprintln(os.Stderr, "Permission denied, please try again.")
			continue
		}
		if err != nil {
			return vncLoginErr(host, err)
		}
		return showVnc(conn, sshDialer(host, sshPort, username, password))
	}
}

// sshDialer logs in over SSH to send files, with password if there is one
// (VNC may not have wanted one). It's called from the viewer while the
// window is open, so anything it asks is asked on the terminal.
func sshDialer(host string, port int, username, password string) func() (*good_ssh.SshConnection, error) {
	return func() (*good_ssh.SshConnection, error) {
		ask := good_ssh.Prompt(prompt)
		attempts := passwordAttempts
		if password != "" {
			// It's the VNC password, so it may well be wrong for SSH, and
			// retrying it only risks locking the account
			attempts = 1
			// Still ask about host keys
			ask = func(question string, echo bool) (string, error) {
				if !echo {
					return password, nil
				}
				return prompt(question, echo)
			}
		}
		var typed string
		conn, err := good_ssh.DialSsh(host, port, username, func(question string, echo bool) (string, error) {
			if echo || password == "" {
				fmt.Fprintln(os.Stderr, "\nSending files needs an answer here:")
			}
			answer, err := ask(question, echo)
			if !echo && password == "" {
				typed = answer
			}
			return answer, err
		}, attempts)
		if errors.Is(err, connection.ErrUnauthorized) {
			return nil, fmt.Errorf("SSH as %s@%s: %w", username, host, err)
		} else if err != nil {
			return nil, err
		}
		if password == "" {
			// Kept for logging in again after a dropped connection
			password = typed
		}
		return conn, nil
	}
}

// vncOptions asks for updates as often as the viewer draws.
var vncOptions = &good_vnc.Options{UpdateInterval: time.Second / FPS}

func showVnc(conn *good_vnc.VncConnection, dialSsh func() (*good_ssh.SshConnection, error)) error {
	defer conn.Close()
	f := conn.Format
	fmt.Printf("Connected to %q: %dx%d, %d bits per pixel (depth %d)\n",
		conn.Name, conn.Width, conn.Height, f.BitsPerPixel, f.Depth)

	files := newTransfers(dialSsh)
	defer files.close()
	return runViewer(conn, files)
}

func vncLoginErr(host string, err error) error {
	if errors.Is(err, connection.ErrUnauthorized) {
		return fmt.Errorf("%s: %w", host, err)
	}
	return err
}
