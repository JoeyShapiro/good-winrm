package main

import (
	"fmt"

	"golang.org/x/crypto/ssh"

	"good-winrm/good_ssh"
)

// savedHostKeys keeps trusted SSH host keys in tap.db, apart from ssh's
// ~/.ssh/known_hosts.
type savedHostKeys struct{}

func (savedHostKeys) HostKeys(host string) ([]ssh.PublicKey, error) {
	s, err := openStore()
	if err != nil {
		return nil, err
	}
	defer s.Close()
	blobs, err := s.HostKeys(host)
	if err != nil {
		return nil, err
	}
	var keys []ssh.PublicKey
	for _, b := range blobs {
		key, err := ssh.ParsePublicKey(b)
		if err != nil {
			return nil, fmt.Errorf("saved host key for %s: %w", host, err)
		}
		keys = append(keys, key)
	}
	return keys, nil
}

func (savedHostKeys) SetHostKey(host string, key ssh.PublicKey) error {
	s, err := openStore()
	if err != nil {
		return err
	}
	defer s.Close()
	return s.SetHostKey(host, key.Marshal())
}

var sshOptions = &good_ssh.Options{HostKeys: savedHostKeys{}}

// removeKnownHost forgets host's keys, so the next connection asks about
// it again.
func removeKnownHost(host string, port int) error {
	s, err := openStore()
	if err != nil {
		return err
	}
	defer s.Close()
	name := good_ssh.HostName(host, port)
	if err := s.RemoveHost(name); err != nil {
		return err
	}
	fmt.Printf("Forgot the key for %s\n", name)
	return nil
}

// knownHostRows are the hosts tap trusts, for tap list.
func knownHostRows() ([][]string, error) {
	s, err := openStore()
	if err != nil {
		return nil, err
	}
	defer s.Close()
	keys, err := s.AllHostKeys()
	if err != nil {
		return nil, err
	}
	var rows [][]string
	for _, k := range keys {
		fingerprint := "(unreadable)"
		if key, err := ssh.ParsePublicKey(k.Key); err == nil {
			fingerprint = key.Type() + " " + ssh.FingerprintSHA256(key)
		}
		rows = append(rows, []string{k.Host, fingerprint})
	}
	return rows, nil
}
