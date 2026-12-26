package main

import (
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"good-winrm/good_ssh"
)

// transfers sends files to and from the remote desktop over SSH, one at a
// time in the background so the window keeps drawing. SSH isn't logged into
// until the first file, and anything it asks is asked in the window.
type transfers struct {
	dial func(ask good_ssh.Prompt) (*good_ssh.SshConnection, error)
	jobs chan transfer
	// questions are from logging in, for the window to ask
	questions chan *question
	quit      chan struct{} // closed when the window is
	done      chan struct{}

	mu sync.Mutex
	// status is shown in the window until statusUntil, or for as long as a
	// transfer is running if that's zero
	status      string
	statusUntil time.Time
}

// question is something logging in over SSH asks. The answer is sent on
// answer, or it's closed if the question was cancelled.
type question struct {
	text   string
	echo   bool
	answer chan string
}

type transfer struct {
	upload bool
	local  string // for downloads, the folder to put it in
	remote string
}

func newTransfers(dial func(ask good_ssh.Prompt) (*good_ssh.SshConnection, error)) *transfers {
	t := &transfers{
		dial:      dial,
		jobs:      make(chan transfer, 100),
		questions: make(chan *question),
		quit:      make(chan struct{}),
		done:      make(chan struct{}),
	}
	go t.run()
	return t
}

// upload sends the local files to remote, which is a folder if there's
// more than one. An empty remote is the home folder.
func (t *transfers) upload(locals []string, remote string) {
	if remote == "" || remote == "~" {
		remote = "."
	}
	if len(locals) > 1 && !strings.HasSuffix(remote, "/") && !strings.HasSuffix(remote, `\`) {
		// So scp fails rather than writing each file over the last
		remote += "/"
	}
	for _, local := range locals {
		t.add(transfer{upload: true, local: local, remote: remote})
	}
}

// download fetches remote into the local Downloads folder.
func (t *transfers) download(remote string) {
	dir, err := downloadsDir()
	if err != nil {
		t.report(err)
		return
	}
	t.add(transfer{local: dir, remote: remote})
}

func (t *transfers) add(job transfer) {
	select {
	case t.jobs <- job:
	default:
		t.report(errors.New("too many files waiting to be sent"))
	}
}

// close stops after the current file, giving up on anything still waiting.
func (t *transfers) close() {
	close(t.quit)
	close(t.jobs)
	<-t.done
}

var errWindowClosed = errors.New("the window was closed")

// ask waits for the window to ask a question and get the answer.
func (t *transfers) ask(text string, echo bool) (string, error) {
	q := &question{text: text, echo: echo, answer: make(chan string, 1)}
	select {
	case t.questions <- q:
	case <-t.quit:
		return "", errWindowClosed
	}
	select {
	case answer, ok := <-q.answer:
		if !ok {
			return "", errors.New("cancelled")
		}
		return answer, nil
	case <-t.quit:
		return "", errWindowClosed
	}
}

// question is a question waiting to be asked, or nil.
func (t *transfers) question() *question {
	select {
	case q := <-t.questions:
		return q
	default:
		return nil
	}
}

// statusText is what to show in the window, if anything.
func (t *transfers) statusText() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	if !t.statusUntil.IsZero() && time.Now().After(t.statusUntil) {
		return ""
	}
	return t.status
}

// setStatus shows s until the next one, or for a few seconds if it's the
// last word on a transfer.
func (t *transfers) setStatus(s string, final bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.status = s
	t.statusUntil = time.Time{}
	if final {
		t.statusUntil = time.Now().Add(5 * time.Second)
	}
}

// report shows err in the window and prints it, for keeping.
func (t *transfers) report(err error) {
	fmt.Fprintf(os.Stderr, "File transfer failed: %v\n", err)
	t.setStatus("Failed: "+err.Error(), true)
}

func (t *transfers) run() {
	defer close(t.done)
	var conn *good_ssh.SshConnection
	defer func() {
		if conn != nil {
			conn.Close()
		}
	}()
	for job := range t.jobs {
		select {
		case <-t.quit:
			return
		default:
		}
		if conn == nil {
			t.setStatus("Logging in over SSH…", false)
			var err error
			if conn, err = t.dial(t.ask); err != nil {
				t.report(err)
				continue
			}
		}
		err := t.do(conn, job)
		if err != nil && isDisconnect(err) {
			// Logged into again for the next file
			conn.Close()
			conn = nil
		}
		if err != nil {
			t.report(err)
		}
	}
}

func (t *transfers) do(conn *good_ssh.SshConnection, job transfer) error {
	if job.upload {
		label := "Uploading " + filepath.Base(job.local)
		t.setStatus(label+"…", false)
		// Progress goes to the terminal and the window
		progress := io.MultiWriter(os.Stderr, statusWriter{t, label})
		if err := conn.Upload(job.local, job.remote, progress); err != nil {
			return err
		}
		t.setStatus("Uploaded "+filepath.Base(job.local), true)
		return nil
	}

	name := remoteBase(job.remote)
	if name == "" {
		return fmt.Errorf("%q isn't a file", job.remote)
	}
	local := unusedPath(filepath.Join(job.local, name))
	label := "Downloading " + name
	t.setStatus(label+"…", false)
	progress := io.MultiWriter(os.Stderr, statusWriter{t, label})
	if err := conn.Download(job.remote, local, progress); err != nil {
		// Don't leave half a file. The name was unused, so it's ours
		os.Remove(local)
		return err
	}
	t.setStatus("Downloaded to "+local, true)
	return nil
}

// statusWriter shows the percentage from scp's progress lines in the
// window, after label. The lines go "path: 42% (n/total) bytes uploaded".
type statusWriter struct {
	t     *transfers
	label string
}

func (w statusWriter) Write(b []byte) (int, error) {
	line := string(b)
	if i := strings.LastIndex(line, ": "); i >= 0 {
		percent, _, _ := strings.Cut(line[i+2:], " ")
		w.t.setStatus(w.label+": "+percent, false)
	}
	return len(b), nil
}

// isDisconnect is whether err means the SSH connection is gone.
func isDisconnect(err error) bool {
	var netErr net.Error
	return errors.Is(err, io.EOF) || errors.Is(err, net.ErrClosed) || errors.As(err, &netErr)
}

// remoteBase is the file name at the end of a remote path, which may be a
// Windows one.
func remoteBase(path string) string {
	path = strings.TrimRight(path, `/\`)
	if i := strings.LastIndexAny(path, `/\`); i >= 0 {
		path = path[i+1:]
	}
	if path == "." || path == ".." || path == "~" {
		return ""
	}
	return path
}

// unusedPath is path, or if that's taken, path with " (2)" or higher before
// the extension, like browsers do, so nothing is written over.
func unusedPath(path string) string {
	ext := filepath.Ext(path)
	stem := strings.TrimSuffix(path, ext)
	for n := 2; ; n++ {
		if _, err := os.Lstat(path); errors.Is(err, os.ErrNotExist) {
			return path
		}
		path = fmt.Sprintf("%s (%d)%s", stem, n, ext)
	}
}

// downloadsDir is the local Downloads folder, made if it's missing.
func downloadsDir() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	dir := filepath.Join(home, "Downloads")
	return dir, os.MkdirAll(dir, 0755)
}
