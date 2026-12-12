package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net"
	"os"
	"strings"
	"time"
)

// ErrSetupComplete reports that no setup or reset code can be issued.
var ErrSetupComplete = errors.New("setup is already complete")

// SetupIssuer issues a fresh one-time setup code, or "" when setup is closed.
type SetupIssuer interface{ Reissue() (string, error) }

type setupReply struct {
	Code  string `json:"code,omitempty"`
	Error string `json:"error,omitempty"`
}

// ServeSetupSocket answers each connection on a Unix socket with a fresh setup
// code. The socket is owner-only and never reachable through port-forward, so
// only a process started in this container, for example by kubectl exec, can
// ask. It removes the socket when ctx ends.
func ServeSetupSocket(ctx context.Context, path string, users SetupIssuer) error {
	if fi, err := os.Lstat(path); err == nil && fi.Mode()&os.ModeType != os.ModeDir {
		os.Remove(path)
	}
	l, err := net.ListenUnix("unix", &net.UnixAddr{Name: path, Net: "unix"})
	if err != nil {
		return err
	}
	l.SetUnlinkOnClose(true)
	if err := os.Chmod(path, 0o600); err != nil {
		l.Close()
		return err
	}
	go func() { <-ctx.Done(); l.Close() }()
	for {
		c, err := l.Accept()
		if err != nil {
			if ctx.Err() != nil {
				return nil
			}
			return err
		}
		c.SetDeadline(time.Now().Add(5 * time.Second))
		var reply setupReply
		if code, err := users.Reissue(); err != nil {
			log.Printf("setup code: %v", err)
			reply.Error = "Cluster Desk could not issue a setup code. Check the pod log."
		} else {
			reply.Code = code
		}
		json.NewEncoder(c).Encode(reply)
		c.Close()
	}
}

// SetupLink asks the running server for a fresh code and returns the welcome
// link for the public URL.
func SetupLink(path, public string) (string, error) {
	c, err := net.DialTimeout("unix", path, 5*time.Second)
	if err != nil {
		return "", fmt.Errorf("Cluster Desk is not accepting setup requests here. Run this inside the cluster-desk pod: %w", err)
	}
	defer c.Close()
	c.SetDeadline(time.Now().Add(10 * time.Second))
	var reply setupReply
	if err := json.NewDecoder(c).Decode(&reply); err != nil {
		return "", err
	}
	if reply.Error != "" {
		return "", errors.New(reply.Error)
	}
	if reply.Code == "" {
		return "", ErrSetupComplete
	}
	return strings.TrimSuffix(public, "/") + "/welcome#code=" + reply.Code, nil
}
