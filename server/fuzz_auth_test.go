package main

import (
	"encoding/json"
	"io"
	"log/slog"
	"net"
	"net/netip"
	"testing"
	"time"
)

// Fuzz targets for AUTH and the pass parser (pass.go). The signing key is made in each run and thrown away: nothing here is a real
// key. FuzzPassCheck feeds the parser either raw bytes or a payload signed with that key, so the claim checks after the signature
// are reached; FuzzAuthRequest sends AUTH through the request handler on a server with no pass settings, with a relay-pass
// server and with -require-pass connect, from two connections.

// FuzzPassCheck: raw never panics. A signed payload that is accepted holds what the checks promise: a valid account, a scope that
// is only connect and relay, a life of at most an hour, and an account that is not revoked.
func FuzzPassCheck(f *testing.F) {
	now := time.Now()
	good, _ := json.Marshal(claims(now))
	f.Add([]byte("v1.e30.AAAA"), good, false)
	f.Add([]byte{}, good, true)
	f.Add([]byte{}, []byte(`{"v":"v1"}`), true)
	f.Add([]byte{}, []byte(`{"v":"v1","kid":"k1","iss":"login.test","aud":"server.test","sub":"github:7","scope":["relay","relay"],"iat":1,"exp":2}`), true)
	f.Add([]byte{}, append(append([]byte(nil), good...), []byte(" {}")...), true)
	f.Fuzz(func(t *testing.T, raw, payload []byte, signed bool) {
		pt := newPassTool(t)
		pt.cfg.revoked["github:7"] = true
		pass := raw
		if signed {
			pass = []byte(pt.sign(payload))
		}
		cl, _, err := pt.cfg.checkPass(pass, time.Now())
		if err != nil {
			return
		}
		if !signed {
			t.Fatalf("a pass of %d bytes with no signature of ours was accepted", len(raw))
		}
		if !validSub(cl.sub) || cl.sub == "github:7" || cl.scopes == 0 || cl.scopes&^(scopeConnect|scopeRelay) != 0 {
			t.Fatalf("accepted %+v", cl)
		}
		if cl.exp > time.Now().Unix()+maxPassLife+passSkew {
			t.Fatalf("a pass that lives to %d", cl.exp)
		}
	})
}

// FuzzPassClaims fuzzes the fields of a pass that is signed with the run's key, so every check after the signature is reached
// with plausible values: the account, the scope list (repeats and unknown names included), when it was issued and how long it
// lives, the issuer and audience, and a key binding. An accepted pass must hold what the checks promise.
func FuzzPassClaims(f *testing.F) {
	f.Add("github:11", byte(1), int32(0), int32(3600), true, true, false)
	f.Add("github:7", byte(2), int32(0), int32(60), true, true, false)
	f.Add("discord:1", byte(3), int32(-30), int32(3601), true, true, false)
	f.Add("github:0", byte(0), int32(5000), int32(1), false, true, true)
	f.Add("github:11", byte(1), int32(-4000), int32(60), true, true, false) // expired
	f.Add("github:11", byte(1), int32(4000), int32(60), true, true, false)  // issued in the future
	f.Add("github:11", byte(9), int32(0), int32(60), true, true, false)     // connect twice
	f.Fuzz(func(t *testing.T, sub string, scopes byte, iatOff, life int32, issOK, audOK, cnf bool) {
		pt := newPassTool(t)
		pt.cfg.revoked["github:7"] = true
		now := time.Now()
		c := claims(now)
		c["sub"] = sub
		var list []string
		for i := 0; i < 4; i++ { // two bits a scope entry: 0 none, 1 connect, 2 relay, 3 an unknown name
			switch scopes >> (2 * uint(i)) & 3 {
			case 1:
				list = append(list, "connect")
			case 2:
				list = append(list, "relay")
			case 3:
				list = append(list, "admin")
			}
		}
		c["scope"] = list
		iat := now.Unix() + int64(iatOff)
		c["iat"], c["exp"] = iat, iat+int64(life)
		if !issOK {
			c["iss"] = "other"
		}
		if !audOK {
			c["aud"] = "other"
		}
		if cnf {
			c["cnf"] = map[string]string{"jkt": "x"}
		}
		cl, _, err := pt.cfg.checkPass([]byte(pt.pass(c)), now)
		if err != nil {
			return
		}
		switch {
		case !validSub(cl.sub) || cl.sub != sub || cl.sub == "github:7":
			t.Fatalf("accepted the account %q (asked %q)", cl.sub, sub)
		case cl.scopes == 0 || cl.scopes&^(scopeConnect|scopeRelay) != 0:
			t.Fatalf("accepted scopes %d from %v", cl.scopes, list)
		case !issOK || !audOK || cnf:
			t.Fatalf("accepted a pass with a wrong issuer or audience, or a key binding: %v %v %v", issOK, audOK, cnf)
		case life <= 0 || life > maxPassLife:
			t.Fatalf("accepted a life of %d s", life)
		case cl.exp != iat+int64(life) || cl.exp+passSkew <= now.Unix() || iat > now.Unix()+passSkew:
			t.Fatalf("accepted exp %d with iat offset %d at %d", cl.exp, iatOff, now.Unix())
		}
		seen := map[string]bool{}
		for _, name := range list {
			if seen[name] {
				t.Fatalf("accepted a scope list with %q twice: %v", name, list)
			}
			seen[name] = true
		}
	})
}

// authWorld is a server and two new connections that have said HELLO. mode: 0 no pass settings, 1 passes for the relay,
// 2 -require-pass connect.
type authWorld struct {
	s       *Server
	pt      *passTool
	conns   [2]*client
	closers []func()
}

func newAuthWorld(t testing.TB, pt *passTool, mode byte) *authWorld {
	s := NewServer(10, false)
	s.log = slog.New(slog.NewTextHandler(io.Discard, nil))
	s.maxPerSub = 2
	if mode%3 != 0 {
		s.pass.Store(pt.cfg)
	}
	if mode%3 == 2 {
		s.requireConnectPass = true
		s.maxUnauth, s.maxUnauthPerAddr = 0, 0
	}
	w := &authWorld{s: s, pt: pt}
	for i := range w.conns {
		a, peer := net.Pipe()
		go io.Copy(io.Discard, peer)
		c := &client{id: uint32(i + 1), conn: a, rooms: map[uint64]*room{}, addr: netip.MustParseAddr("127.0.0.1"), ip: [4]byte{127, 0, 0, 1}}
		w.conns[i] = c
		w.closers = append(w.closers, func() { c.stopOutput(); c.waitOutput(); peer.Close() })
		if !s.requireConnectPass {
			s.clients[c.id] = c
		}
		h := &writer{}
		h.str("NPWR00001_00", 12)
		h.str([]string{"alice", "bob"}[i], 16)
		h.u16(3658)
		s.handle(c, msgHello, append([]byte{0, 0, 0, 1}, h.b...))
	}
	return w
}

func (w *authWorld) close() {
	for _, f := range w.closers {
		f()
	}
}

// fuzzAuthBody is an AUTH request body: req, version 1, the pass as a blob.
func fuzzAuthBody(pass string) []byte {
	b := &writer{}
	b.u8(1)
	b.blob([]byte(pass))
	return append([]byte{0, 0, 0, 5}, b.b...)
}

// FuzzAuthRequest: AUTH as raw request bodies, and with a payload signed by the run's key, twice from one connection (a refresh
// or a refusal) and once from the other. Afterwards every account the server counts belongs to a connection that holds it.
func FuzzAuthRequest(f *testing.F) {
	now := time.Now()
	cc := claims(now)
	cc["scope"] = []string{"connect", "relay"}
	cc["sub"] = "github:11"
	good, _ := json.Marshal(cc)
	f.Add(byte(2), byte(0), []byte{}, good)
	f.Add(byte(1), byte(1), []byte{}, good)
	f.Add(byte(0), byte(0), []byte{0, 0, 0, 5, 1, 0, 3, 'a', 'b', 'c'}, good)
	f.Add(byte(2), byte(0), []byte{0, 0, 0, 5}, []byte(`{}`))
	f.Add(byte(2), byte(0), []byte{0, 0, 0, 5, 2, 0, 0}, good)
	f.Fuzz(func(t *testing.T, mode, sel byte, raw, payload []byte) {
		pt := newPassTool(t)
		w := newAuthWorld(t, pt, mode)
		defer w.close()
		a, b := w.conns[0], w.conns[1]
		body := raw
		if len(raw) == 0 || sel&1 == 1 {
			body = fuzzAuthBody(pt.sign(payload))
		}
		w.s.handle(a, msgAuth, body)
		w.s.handle(a, msgAuth, body)
		w.s.handle(b, msgAuth, body)
		w.s.handle(b, msgGetCaps, []byte{0, 0, 0, 6})

		w.s.mu.Lock()
		defer w.s.mu.Unlock()
		held := map[string]int{}
		for _, c := range w.conns {
			if c.sub != "" {
				held[c.sub]++
				if !validSub(c.sub) || c.passScopes == 0 {
					t.Fatalf("connection %d holds %q with scopes %d", c.id, c.sub, c.passScopes)
				}
			}
		}
		for sub, n := range w.s.subConns {
			if held[sub] != n {
				t.Fatalf("server counts %d connections for %q, %d hold it", n, sub, held[sub])
			}
		}
		for sub, n := range held {
			if w.s.subConns[sub] != n {
				t.Fatalf("%d connections hold %q, the server counts %d", n, sub, w.s.subConns[sub])
			}
		}
	})
}
