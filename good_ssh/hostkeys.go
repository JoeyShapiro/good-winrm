package good_ssh

import (
	"bytes"
	"errors"
	"fmt"
	"net"
	"slices"
	"strconv"
	"strings"
	"sync"

	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/knownhosts"
)

// HostKeys keeps the host keys a client trusts. Hosts are named like in
// known_hosts: the host, or [host]:port when the port isn't 22.
type HostKeys interface {
	HostKeys(host string) ([]ssh.PublicKey, error)
	// SetHostKey makes key the only one trusted for host
	SetHostKey(host string, key ssh.PublicKey) error
}

// HostName is how host and port are named for HostKeys.
func HostName(host string, port int) string {
	return knownhosts.Normalize(net.JoinHostPort(host, strconv.Itoa(port)))
}

// memoryHostKeys trusts hosts only until the program exits, for when
// Options has no HostKeys.
type memoryHostKeys struct {
	mu   sync.Mutex
	keys map[string]ssh.PublicKey
}

func (m *memoryHostKeys) HostKeys(host string) ([]ssh.PublicKey, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if key, ok := m.keys[host]; ok {
		return []ssh.PublicKey{key}, nil
	}
	return nil, nil
}

func (m *memoryHostKeys) SetHostKey(host string, key ssh.PublicKey) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.keys == nil {
		m.keys = make(map[string]ssh.PublicKey)
	}
	m.keys[host] = key
	return nil
}

var defaultHostKeys = &memoryHostKeys{}

// hostKeyChecker checks host keys against keys, asking before trusting a
// new host, or one whose key changed, like ssh does.
type hostKeyChecker struct {
	keys   HostKeys
	prompt Prompt
}

func (h *hostKeyChecker) check(hostname string, _ net.Addr, key ssh.PublicKey) error {
	name := knownhosts.Normalize(hostname)
	known, err := h.keys.HostKeys(name)
	if err != nil {
		return err
	}
	for _, k := range known {
		if bytes.Equal(k.Marshal(), key.Marshal()) {
			return nil
		}
	}

	var question string
	if len(known) > 0 {
		question = fmt.Sprintf("WARNING: the host key for %s has changed.\n"+
			"That's expected if the server was reinstalled or rebuilt, but it could also be\n"+
			"someone else pretending to be it.\n"+
			"Known key: %s\n"+
			"New key:   %s\n"+
			"Replace the known key (yes/no)? ",
			name, fingerprint(known[0]), fingerprint(key))
	} else {
		question = fmt.Sprintf("The authenticity of host '%s' can't be established.\n"+
			"%s key fingerprint is %s.\n"+
			"Are you sure you want to continue connecting (yes/no)? ",
			name, key.Type(), ssh.FingerprintSHA256(key))
	}
	answer, err := h.prompt(question, true)
	if err != nil {
		return err
	}
	if strings.TrimSpace(answer) != "yes" {
		return errors.New("host key verification failed")
	}
	return h.keys.SetHostKey(name, key)
}

func fingerprint(key ssh.PublicKey) string {
	return key.Type() + " " + ssh.FingerprintSHA256(key)
}

// algorithms returns the host key algorithms for the key types already known
// for addr. Without this the server may present a different key type than
// the one on file, which looks like a changed key.
func (h *hostKeyChecker) algorithms(addr string) []string {
	known, err := h.keys.HostKeys(knownhosts.Normalize(addr))
	if err != nil {
		return nil
	}
	var algos []string
	for _, k := range known {
		names := []string{k.Type()}
		if names[0] == ssh.KeyAlgoRSA {
			names = []string{ssh.KeyAlgoRSASHA512, ssh.KeyAlgoRSASHA256, ssh.KeyAlgoRSA}
		}
		for _, name := range names {
			if !slices.Contains(algos, name) {
				algos = append(algos, name)
			}
		}
	}
	return algos
}
