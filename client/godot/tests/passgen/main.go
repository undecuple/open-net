// SPDX-License-Identifier: MIT (see LICENSE)

// passgen writes a throwaway Ed25519 key file and sign-in passes for the extension's sign-in test (run.sh). Nothing it
// makes is a real key or pass: the key pair exists only for one test run, and the folder is deleted afterwards.
//
//	go run ./client/godot/tests/passgen <folder>
//
// It writes keys (mode 0600, "<kid> <base64url key>" as -pass-key-file reads it), good (a pass with the connect
// scope, signed by that key) and bad (the same claims signed by another key, which the server refuses). The issuer is
// login.test and the audience server.test.
package main

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"time"
)

var b64 = base64.RawURLEncoding

func sign(priv ed25519.PrivateKey, claims map[string]any) string {
	payload, err := json.Marshal(claims)
	if err != nil {
		panic(err)
	}
	head := "v1." + b64.EncodeToString(payload)
	return head + "." + b64.EncodeToString(ed25519.Sign(priv, []byte(head)))
}

func main() {
	if len(os.Args) != 2 {
		fmt.Fprintln(os.Stderr, "usage: passgen <folder>")
		os.Exit(2)
	}
	dir := os.Args[1]
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		panic(err)
	}
	_, other, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		panic(err)
	}
	now := time.Now()
	claims := map[string]any{
		"v": "v1", "kid": "k1", "iss": "login.test", "aud": "server.test", "sub": "github:1",
		"scope": []string{"connect"}, "iat": now.Unix(), "exp": now.Add(time.Hour).Unix(),
	}
	files := map[string]string{
		"keys": "k1 " + b64.EncodeToString(pub) + "\n",
		"good": sign(priv, claims),
		"bad":  sign(other, claims),
	}
	for name, text := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o600); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
	}
}
