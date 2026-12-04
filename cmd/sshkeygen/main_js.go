//go:build js && wasm

// This binary runs once in a dedicated browser worker. Only the public line
// and passphrase-encrypted OpenSSH file cross the worker boundary.
package main

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/pem"
	"strings"
	"syscall/js"

	"golang.org/x/crypto/ssh"
)

func main() {
	pass := []byte(js.Global().Get("phrase").String())
	js.Global().Set("phrase", js.Undefined())
	defer clear(pass)
	fail := func() { js.Global().Call("postMessage", false) }
	if len(pass) < 12 || len(pass) > 512 {
		fail()
		return
	}
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		fail()
		return
	}
	defer clear(priv)
	key, err := ssh.NewPublicKey(pub)
	if err != nil {
		fail()
		return
	}
	block, err := ssh.MarshalPrivateKeyWithPassphrase(priv, "", pass)
	if err != nil {
		fail()
		return
	}
	js.Global().Call("postMessage", map[string]any{"publicKey": strings.TrimSpace(string(ssh.MarshalAuthorizedKey(key))), "encrypted": string(pem.EncodeToMemory(block)), "fingerprint": ssh.FingerprintSHA256(key)})
}
