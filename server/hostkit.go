package main

// Shared parts of `open-net init`, `open-net host` and `open-net pass` (initcmd.go, hostcmd.go): the checks on what an admin
// types, the join link, and the signing key a friends-only server uses. See docs/public-server.md ("Set a server up with
// open-net init").
//
// Friends-only servers use the sign-in passes the server already has (pass.go): -pass-key-file, -pass-issuer,
// -pass-audience and -require-pass connect. The "pass" an admin hands a friend is a signed pass; the secret is the signing
// key, which stays with the admin, in a file of mode 0600, and is never printed or logged.

import (
	"bufio"
	"crypto/ed25519"
	crand "crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"math/big"
	"net"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

const (
	hostDefaultPort = 36100
	// hostIssuer is the issuer every pass made by these commands carries.
	hostIssuer = "open-net-host"
	// maxLabelRunes is the longest join link label, as the app's add link allows.
	maxLabelRunes = 64
	// passFileMax is the largest signing key file read.
	passFileMax = 4 << 10
)

// checkPublicHost checks the public name or address of a server by the rules the app's add link applies to its server
// field (app/internal/addlink.Host): an IPv4 or IPv6 address, or a DNS name of letters, digits and hyphens whose last label
// starts with a letter. It returns the host in lower case, without brackets or a trailing dot. A test in the app module
// (app/internal/addlink/hostlink_test.go) keeps the two in step.
func checkPublicHost(s string) (string, error) {
	bad := errors.New("the address must be a host name or an IP address, for example play.example.org or 203.0.113.7")
	if s == "" {
		return "", errors.New("the address is empty: give the host name or IP address players will use")
	}
	if len(s) > 255 {
		return "", errors.New("the address is too long")
	}
	literal, bracketed := s, strings.HasPrefix(s, "[") && strings.HasSuffix(s, "]")
	if bracketed {
		literal = s[1 : len(s)-1]
	}
	if ip := net.ParseIP(literal); ip != nil && (!bracketed || strings.Contains(literal, ":")) {
		return ip.String(), nil
	}
	name := strings.TrimSuffix(strings.ToLower(s), ".")
	if name == "" || len(name) > 253 {
		return "", bad
	}
	labels := strings.Split(name, ".")
	for _, label := range labels {
		if label == "" || len(label) > 63 || label[0] == '-' || label[len(label)-1] == '-' {
			return "", bad
		}
		for i := 0; i < len(label); i++ {
			c := label[i]
			if !(c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '-') {
				return "", bad
			}
		}
	}
	if last := labels[len(labels)-1]; last[0] < 'a' || last[0] > 'z' {
		return "", bad
	}
	for _, label := range labels {
		if n, err := strconv.ParseUint(label, 0, 64); (err == nil && strconv.FormatUint(n, 10) != label) ||
			(errors.Is(err, strconv.ErrRange) && !(label[0] >= '1' && label[0] <= '9' && strings.Trim(label, "0123456789") == "")) {
			return "", bad
		}
	}
	return name, nil
}

// checkLabel checks the optional name shown with a join link: valid text, printable, at most maxLabelRunes.
func checkLabel(s string) (string, error) {
	if !utf8.ValidString(s) {
		return "", errors.New("the name is not valid text")
	}
	s = strings.TrimSpace(s)
	if utf8.RuneCountInString(s) > maxLabelRunes {
		return "", fmt.Errorf("the name is longer than %d characters", maxLabelRunes)
	}
	for _, r := range s {
		if !unicode.IsPrint(r) {
			return "", errors.New("the name has a character that cannot be shown")
		}
	}
	return s, nil
}

// checkPort checks a port for the settings file: 1 to 65535.
func checkPort(n int) error {
	if n < 1 || n > 65535 {
		return fmt.Errorf("the port must be a number from 1 to 65535, not %d", n)
	}
	return nil
}

// joinLink is the link a player opens to add this server: the public address and port, and a label if there is one, in the
// form of the app's open-net://add links (app/internal/addlink). Nothing else goes in it: no pass, no key.
func joinLink(host string, port int, label string) string {
	q := "server=" + url.QueryEscape(host) + "&port=" + strconv.Itoa(port)
	if label != "" {
		q += "&name=" + url.QueryEscape(label)
	}
	return "open-net://add?" + q
}

// audienceFor is the audience passes for a server carry: its public address and port.
func audienceFor(host string, port int) string { return net.JoinHostPort(host, strconv.Itoa(port)) }

// signingKey is the secret half of a friends-only server: it makes the passes. The file holds the seed; whoever reads it can
// make passes for the server, so it is mode 0600 and nothing in this package prints it.
type signingKey struct {
	kid      string
	issuer   string
	audience string
	seed     []byte
}

func newSigningKey(audience string) (*signingKey, error) {
	seed := make([]byte, ed25519.SeedSize)
	if _, err := crand.Read(seed); err != nil {
		return nil, err
	}
	id := make([]byte, 3)
	if _, err := crand.Read(id); err != nil {
		return nil, err
	}
	return &signingKey{kid: "k" + hex.EncodeToString(id), issuer: hostIssuer, audience: audience, seed: seed}, nil
}

func (k *signingKey) private() ed25519.PrivateKey { return ed25519.NewKeyFromSeed(k.seed) }

func (k *signingKey) public() ed25519.PublicKey {
	return k.private().Public().(ed25519.PublicKey)
}

// config is the pass setting a server started with this key runs under.
func (k *signingKey) config() *passConfig {
	return &passConfig{keys: map[string]ed25519.PublicKey{k.kid: k.public()}, revoked: map[string]bool{}, issuer: k.issuer, aud: k.audience}
}

// keyFileLine is the line the server's key file holds for this key: "<kid> <base64url public key>".
func (k *signingKey) keyFileLine() string {
	return k.kid + " " + base64.RawURLEncoding.EncodeToString(k.public()) + "\n"
}

// encode is the text of the signing key file.
func (k *signingKey) encode() string {
	return "# open-net pass signing key. SECRET: whoever reads this file can make passes for your server.\n" +
		"# Keep it mode 0600 and out of backups you share. `open-net pass -key FILE` makes a pass from it.\n" +
		"kid " + k.kid + "\n" +
		"issuer " + k.issuer + "\n" +
		"audience " + k.audience + "\n" +
		"seed " + base64.RawURLEncoding.EncodeToString(k.seed) + "\n"
}

// readSigningKey reads a signing key file. It refuses a file that group or others can read, with the check the server applies
// to its own key files. Errors name the file, never its content.
func readSigningKey(path string) (*signingKey, error) {
	b, err := openPassFile("signing key file", path, passFileMax)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, fmt.Errorf("signing key file %s does not exist", path) // the same words on every system
	}
	if err != nil {
		return nil, err
	}
	k := &signingKey{}
	sc := bufio.NewScanner(strings.NewReader(string(b)))
	seen := map[string]bool{}
	for n := 1; sc.Scan(); n++ {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		key, val, ok := strings.Cut(line, " ")
		val = strings.TrimSpace(val)
		if !ok || val == "" || seen[key] {
			return nil, fmt.Errorf("signing key file %s line %d: want one \"<name> <value>\" per name", path, n)
		}
		seen[key] = true
		switch key {
		case "kid":
			k.kid = val
		case "issuer":
			k.issuer = val
		case "audience":
			k.audience = val
		case "seed":
			if k.seed, err = base64.RawURLEncoding.Strict().DecodeString(val); err != nil || len(k.seed) != ed25519.SeedSize {
				return nil, fmt.Errorf("signing key file %s line %d: the seed must be %d bytes in base64url without padding", path, n, ed25519.SeedSize)
			}
		default:
			return nil, fmt.Errorf("signing key file %s line %d: unknown name %q", path, n, key)
		}
	}
	if !validKid(k.kid) || k.issuer == "" || k.audience == "" || len(k.seed) != ed25519.SeedSize {
		return nil, fmt.Errorf("signing key file %s is incomplete: it needs kid, issuer, audience and seed", path)
	}
	return k, nil
}

// maxFriendLife is the longest a pass lives (the server's limit).
const maxFriendLife = time.Duration(maxPassLife) * time.Second

// mintPass makes a pass for sub that is valid from now for life: connect and relay scope. The pass is a bearer token; the
// caller prints it to the admin and nowhere else.
func (k *signingKey) mintPass(sub string, now time.Time, life time.Duration) (string, error) {
	if !validSub(sub) {
		return "", errors.New("the friend number must be digits only, 1 to 19 of them, with no leading zero")
	}
	if life <= 0 || life > maxFriendLife {
		return "", fmt.Errorf("a pass lives from 1 second to %d minutes", maxPassLife/60)
	}
	pl := struct {
		V     string   `json:"v"`
		Kid   string   `json:"kid"`
		Iss   string   `json:"iss"`
		Aud   string   `json:"aud"`
		Sub   string   `json:"sub"`
		Scope []string `json:"scope"`
		Iat   int64    `json:"iat"`
		Exp   int64    `json:"exp"`
	}{"v1", k.kid, k.issuer, k.audience, sub, []string{"connect", "relay"}, now.Unix(), now.Add(life).Unix()}
	body, err := json.Marshal(pl)
	if err != nil {
		return "", err
	}
	head := "v1." + base64.RawURLEncoding.EncodeToString(body)
	return head + "." + base64.RawURLEncoding.EncodeToString(ed25519.Sign(k.private(), []byte(head))), nil
}

// randomFriend returns a friend number for a pass made without -friend: nine digits, so one pass does not share another's
// account count (-pass-max-conns-per-sub) or revoke line.
func randomFriend() (string, error) {
	n, err := crand.Int(crand.Reader, big.NewInt(900_000_000))
	if err != nil {
		return "", err
	}
	return strconv.FormatInt(n.Int64()+100_000_000, 10), nil
}

// friendSub is the account name a pass for friend carries. The server accepts only github:<number> and discord:<number>;
// the number here is only a label for the friend, and nothing looks it up.
func friendSub(friend string) string { return "github:" + friend }

// secretDirMode refuses a folder that group or others can enter, for a folder that holds a signing key.
func secretDirMode(dir string) error {
	fi, err := os.Stat(dir)
	if err != nil {
		return err
	}
	if !fi.IsDir() {
		return fmt.Errorf("%s is not a folder", dir)
	}
	if fi.Mode().Perm()&0o077 != 0 && !isWindows() {
		return fmt.Errorf("%s can be entered by group or others and will hold a signing key: run chmod 700 on it, or pick another folder", dir)
	}
	return nil
}
