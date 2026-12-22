package main

// `open-net init`: asks a server admin four questions (the public address, the port, who may join, where data is kept) and
// writes a settings file the server accepts, plus a systemd unit or a Docker Compose snippet. It reads nothing from the
// environment and starts nothing. See docs/public-server.md.

import (
	"bufio"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
)

const (
	whoOpen    = "open"
	whoFriends = "friends"

	formatSystemd = "systemd"
	formatDocker  = "docker"

	dataMemory = "memory"
	dataDisk   = "disk"

	// The folders the two deployments keep data in: the systemd unit's StateDirectory, and the folder the Docker image makes
	// for the container's user (docker/Dockerfile).
	systemdStateRoot   = "/var/lib/"
	systemdDefaultData = "/var/lib/psnr"
	dockerData         = "/var/lib/open-net"

	// Where the server finds its public key file: systemd's credentials folder for the unit (LoadCredential), and the mount the
	// Docker snippet makes.
	systemdKeyPath = "/run/credentials/open-net.service/pass-keys"
	dockerKeyPath  = "/run/open-net/pass-keys"

	envFileName  = "open-net.env"
	unitFileName = "open-net.service"
	composeName  = "docker-compose.open-net.yml"
	keysFileName = "pass-keys"
	signingName  = "pass-signing.key"
)

func isWindows() bool { return runtime.GOOS == "windows" }

// initOptions are the answers and flags of `open-net init`.
type initOptions struct {
	address string // public host name or IP address
	port    int
	who     string // whoOpen or whoFriends
	data    string // dataMemory or a folder
	format  string // formatSystemd or formatDocker
	out     string // folder to write into; empty prints
	force   bool
}

// outFile is one file `init` makes.
type outFile struct {
	name   string
	body   string
	secret bool // holds a secret: never printed, written with mode 0600 into a folder only the owner can enter
	print  bool // may be shown when no -out is given
}

// checkDataDir checks a folder answer for the settings file. The files it goes into are read by systemd's EnvironmentFile and by
// Docker's env-file, which read quotes and spaces differently, so only plain path characters are accepted.
func checkDataDir(format, dir string) (string, error) {
	if dir == dataDisk {
		dir = systemdDefaultData
		if format == formatDocker {
			dir = dockerData
		}
	}
	if !path.IsAbs(dir) || dir == "/" || len(dir) > 200 || path.Clean(dir) != strings.TrimSuffix(dir, "/") {
		return "", fmt.Errorf("the data folder %q must be a full path such as %s, with no .. or doubled slashes, or the word memory", dir, systemdDefaultData)
	}
	dir = strings.TrimSuffix(dir, "/")
	for i := 0; i < len(dir); i++ {
		c := dir[i]
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '/' || c == '.' || c == '-' || c == '_') {
			return "", fmt.Errorf("the data folder %q has a character other than letters, digits and / . - _", dir)
		}
	}
	switch format {
	case formatSystemd:
		rest := strings.TrimPrefix(dir, systemdStateRoot)
		if !strings.HasPrefix(dir, systemdStateRoot) || rest == "" || strings.Contains(rest, "/") {
			// StateDirectory makes /var/lib/<name> only, and the score store does not make missing folders.
			return "", fmt.Errorf("with systemd the data folder must be /var/lib/<name>, one folder directly under /var/lib that the unit's StateDirectory makes (%s, for example), not %s", systemdDefaultData, dir)
		}
		if rest == "private" {
			return "", fmt.Errorf("%s is the folder systemd keeps for services with DynamicUser, as this unit has: give another name", dir)
		}
	case formatDocker:
		if dir != dockerData {
			return "", fmt.Errorf("with Docker the data folder is %s, the folder the image prepares for its user; to keep data elsewhere, mount a volume there", dockerData)
		}
	}
	return dir, nil
}

// stateDirName is the StateDirectory name for dir (/var/lib/<name>; checkDataDir allows nothing deeper).
func stateDirName(dir string) string {
	return strings.TrimPrefix(dir, systemdStateRoot)
}

// unitKeysPath is the full path of pass-keys in the -out folder, as a systemd unit's LoadCredential line names it.
func unitKeysPath(out string) string {
	abs := out
	if a, err := filepath.Abs(out); err == nil {
		abs = a
	}
	return filepath.ToSlash(filepath.Join(abs, keysFileName))
}

// checkUnitKeysPath refuses a path systemd would not read as written: a % is a unit specifier, and a space, a newline or a
// Windows drive or backslash has no place in a LoadCredential line.
func checkUnitKeysPath(p string) error {
	ok := strings.HasPrefix(p, "/")
	for i := 0; ok && i < len(p); i++ {
		c := p[i]
		ok = c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '/' || c == '.' || c == '-' || c == '_'
	}
	if !ok {
		return fmt.Errorf("the systemd unit's LoadCredential line names the -out folder by its full path, %q: use a folder whose full path has only letters, digits and / . - _, on the server itself (for example -out /etc/open-net)", p)
	}
	return nil
}

// validate checks every answer and returns the options in normal form. The first problem is the error.
func (o initOptions) validate() (initOptions, error) {
	var err error
	if o.address, err = checkPublicHost(o.address); err != nil {
		return o, err
	}
	if err = checkPort(o.port); err != nil {
		return o, err
	}
	switch o.who {
	case whoOpen, whoFriends:
	default:
		return o, fmt.Errorf("who may join must be %q or %q, not %q", whoOpen, whoFriends, o.who)
	}
	switch o.format {
	case formatSystemd, formatDocker:
	default:
		return o, fmt.Errorf("the snippet must be %q or %q, not %q", formatSystemd, formatDocker, o.format)
	}
	if o.data != dataMemory {
		if o.data, err = checkDataDir(o.format, o.data); err != nil {
			return o, err
		}
	}
	if o.who == whoFriends && o.out == "" {
		return o, errors.New("a friends-only server needs -out FOLDER: its signing key is a secret and is never printed")
	}
	if o.who == whoFriends && o.format == formatSystemd {
		if err := checkUnitKeysPath(unitKeysPath(o.out)); err != nil {
			return o, err
		}
	}
	return o, nil
}

// renderEnv is the settings file. Names are the server's own variables (deploy/open-net.env.example); a test checks that each
// one is a real flag.
func renderEnv(o initOptions) string {
	var w strings.Builder
	aud := audienceFor(o.address, o.port)
	fmt.Fprintf(&w, "# open-net settings written by `open-net init`. Every other setting keeps its default; deploy/open-net.env.example lists them.\n")
	fmt.Fprintf(&w, "# Players reach this server at %s (TCP and UDP). Who may join: %s.\n", aud, map[string]string{whoOpen: "anyone", whoFriends: "friends with a pass"}[o.who])
	fmt.Fprintf(&w, "OPEN_NET_ADDR=:%d\n", o.port)
	fmt.Fprintf(&w, "OPEN_NET_LOG_FORMAT=json\n")
	if o.data != dataMemory {
		fmt.Fprintf(&w, "OPEN_NET_DB=file:%s/scores.json\n", o.data)
	}
	if o.who == whoFriends {
		keys := systemdKeyPath
		if o.format == formatDocker {
			keys = dockerKeyPath
		}
		fmt.Fprintf(&w, "OPEN_NET_PASS_KEY_FILE=%s\n", keys)
		fmt.Fprintf(&w, "OPEN_NET_PASS_ISSUER=%s\n", hostIssuer)
		fmt.Fprintf(&w, "OPEN_NET_PASS_AUDIENCE=%s\n", aud)
		fmt.Fprintf(&w, "OPEN_NET_REQUIRE_PASS=connect\n")
	}
	return w.String()
}

// hardening is the sandboxing of deploy/open-net.service, in its order. TestInitUnitKeepsDeployHardening checks that this
// list still matches that file.
var hardening = []string{
	"Restart=on-failure",
	"RestartSec=2",
	"DynamicUser=yes",
	"LimitNOFILE=16384",
	"NoNewPrivileges=yes",
	"ProtectSystem=strict",
	"ProtectHome=yes",
	"PrivateTmp=yes",
	"PrivateDevices=yes",
	"ProtectKernelTunables=yes",
	"ProtectKernelModules=yes",
	"ProtectControlGroups=yes",
	"RestrictAddressFamilies=AF_INET AF_INET6",
	"RestrictNamespaces=yes",
	"LockPersonality=yes",
	"MemoryDenyWriteExecute=yes",
	"SystemCallArchitectures=native",
}

// renderUnit is a systemd unit for this server, the sandboxing of deploy/open-net.service with the settings file named.
func renderUnit(o initOptions) string {
	var w strings.Builder
	fmt.Fprintf(&w, "# systemd unit written by `open-net init`. Copy the binary to /usr/local/bin/open-net, the settings file to\n")
	fmt.Fprintf(&w, "# /etc/open-net/%s and this file to /etc/systemd/system/%s, then:\n", envFileName, unitFileName)
	fmt.Fprintf(&w, "#   systemctl daemon-reload && systemctl enable --now open-net\n")
	fmt.Fprintf(&w, "# Allow %d/tcp and %d/udp in your firewall, and nothing else for open-net.\n", o.port, o.port)
	fmt.Fprintf(&w, "[Unit]\nDescription=open-net matchmaking server\nAfter=network-online.target\nWants=network-online.target\n\n[Service]\n")
	fmt.Fprintf(&w, "ExecStart=/usr/local/bin/open-net\n")
	fmt.Fprintf(&w, "EnvironmentFile=/etc/open-net/%s\n", envFileName)
	for _, l := range hardening {
		fmt.Fprintf(&w, "%s\n", l)
	}
	if o.data != dataMemory {
		fmt.Fprintf(&w, "# the scores file lives in %s\nStateDirectory=%s\n", o.data, stateDirName(o.data))
	}
	if o.who == whoFriends {
		fmt.Fprintf(&w, "# the public key file reaches the service as a credential owned by its user, at %s. systemd copies it at\n", systemdKeyPath)
		fmt.Fprintf(&w, "# each start from the folder init wrote it to; if you move it (to /etc/open-net, for example), change the path here.\n")
		fmt.Fprintf(&w, "LoadCredential=%s:%s\n", keysFileName, unitKeysPath(o.out))
	}
	fmt.Fprintf(&w, "\n[Install]\nWantedBy=multi-user.target\n")
	return w.String()
}

// renderCompose is a Docker Compose service for this server, with the settings of docker/docker-compose.public.yml that apply.
func renderCompose(o initOptions) string {
	var w strings.Builder
	fmt.Fprintf(&w, "# Docker Compose service written by `open-net init`. Build the image from the repository root first:\n")
	fmt.Fprintf(&w, "#   docker build -f docker/Dockerfile -t open-net .   (docker/README.md)\n")
	fmt.Fprintf(&w, "# Then keep %s next to this file and run: docker compose -f %s up -d\n", envFileName, composeName)
	fmt.Fprintf(&w, "# Docker's published ports bypass ufw and firewalld rules: check from outside which ports answer.\n")
	fmt.Fprintf(&w, "services:\n  open-net:\n    image: open-net\n    restart: unless-stopped\n")
	fmt.Fprintf(&w, "    user: \"10001:10001\"\n    cap_drop: [ALL]\n    security_opt:\n      - no-new-privileges:true\n    read_only: true\n")
	fmt.Fprintf(&w, "    tmpfs:\n      - /tmp:size=16m,mode=1777\n")
	fmt.Fprintf(&w, "    ulimits:\n      nofile: { soft: 16384, hard: 16384 }\n")
	fmt.Fprintf(&w, "    env_file:\n      - ./%s\n", envFileName)
	fmt.Fprintf(&w, "    ports:\n      - \"%d:%d\"\n      - \"%d:%d/udp\"\n", o.port, o.port, o.port, o.port)
	if o.data != dataMemory || o.who == whoFriends {
		fmt.Fprintf(&w, "    volumes:\n")
		if o.data != dataMemory {
			fmt.Fprintf(&w, "      - open-net-data:%s\n", o.data)
		}
		if o.who == whoFriends {
			fmt.Fprintf(&w, "      # the container's user must own the key file and nothing else may read it:\n")
			fmt.Fprintf(&w, "      #   sudo chown 10001:10001 %s && sudo chmod 0400 %s\n", keysFileName, keysFileName)
			fmt.Fprintf(&w, "      - ./%s:%s:ro\n", keysFileName, dockerKeyPath)
		}
	}
	if o.data != dataMemory {
		fmt.Fprintf(&w, "volumes:\n  open-net-data:\n")
	}
	return w.String()
}

// plan is every file `init` makes for o, in the order they are reported. It makes a new signing key for a friends-only server.
func plan(o initOptions) ([]outFile, error) {
	files := []outFile{{name: envFileName, body: renderEnv(o), print: true}}
	if o.format == formatSystemd {
		files = append(files, outFile{name: unitFileName, body: renderUnit(o), print: true})
	} else {
		files = append(files, outFile{name: composeName, body: renderCompose(o), print: true})
	}
	if o.who == whoFriends {
		k, err := newSigningKey(audienceFor(o.address, o.port))
		if err != nil {
			return nil, err
		}
		files = append(files, outFile{name: keysFileName, body: "# public keys passes are checked against; written by `open-net init`\n" + k.keyFileLine(), secret: true},
			outFile{name: signingName, body: k.encode(), secret: true})
	}
	return files, nil
}

// checkTargets refuses, before anything is written, a folder or file that cannot be used: a folder group or others can enter
// (when a secret goes in it), a file that exists without force, or anything that is not a plain file.
func checkTargets(dir string, files []outFile, force bool) error {
	secrets := false
	for _, f := range files {
		secrets = secrets || f.secret
	}
	if fi, err := os.Stat(dir); err == nil {
		if secrets {
			if err := secretDirMode(dir); err != nil {
				return err
			}
		} else if !fi.IsDir() {
			return fmt.Errorf("%s is not a folder", dir)
		}
	} else if !os.IsNotExist(err) {
		return err
	}
	for _, f := range files {
		p := filepath.Join(dir, f.name)
		fi, err := os.Lstat(p)
		switch {
		case os.IsNotExist(err):
		case err != nil:
			return err
		case !fi.Mode().IsRegular():
			return fmt.Errorf("%s exists and is not a plain file: not touching it", p)
		case !force:
			return fmt.Errorf("%s already exists: not overwriting it. Move it away, pick another -out folder, or add -force to replace it", p)
		}
	}
	return nil
}

// renameFile is os.Rename; a test makes it fail to check that writeFiles puts everything back.
var renameFile = os.Rename

// writeFiles writes files into dir (made with mode 0700 if missing), each with mode 0600, all or nothing. Every file is written
// before any is replaced: a new one under its own name, one that exists (replaced only with force) as NAME.new. Then each old
// file moves to NAME.old and NAME.new takes its place. If any step fails, the old files are put back and the files this call
// made are removed; the .old copies are removed when every file is in place.
func writeFiles(dir string, files []outFile, force bool) error {
	if err := checkTargets(dir, files, force); err != nil {
		return err
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	var made, staged, swapped []string // made: new files; staged: files with a NAME.new; swapped: files whose old copy is NAME.old
	undo := func(err error) error {
		for i := len(swapped) - 1; i >= 0; i-- {
			os.Rename(swapped[i]+".old", swapped[i])
		}
		for _, p := range staged {
			os.Remove(p + ".new")
		}
		for _, p := range made {
			os.Remove(p)
		}
		return err
	}
	for _, f := range files {
		p := filepath.Join(dir, f.name)
		_, statErr := os.Lstat(p)
		exists := statErr == nil
		target := p
		if exists {
			for _, left := range []string{".new", ".old"} {
				if _, err := os.Lstat(p + left); !os.IsNotExist(err) {
					return undo(fmt.Errorf("%s%s exists, perhaps from an interrupted run: move it away first", p, left))
				}
			}
			target = p + ".new"
		}
		fh, err := os.OpenFile(target, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
		if err != nil {
			return undo(err)
		}
		if _, err = io.WriteString(fh, f.body); err == nil {
			err = fh.Chmod(0o600)
		}
		if cerr := fh.Close(); err == nil {
			err = cerr
		}
		if err != nil {
			os.Remove(target)
			return undo(err)
		}
		if exists {
			staged = append(staged, p)
		} else {
			made = append(made, p)
		}
	}
	for _, p := range staged {
		if err := renameFile(p, p+".old"); err != nil {
			return undo(err)
		}
		swapped = append(swapped, p)
		if err := renameFile(p+".new", p); err != nil {
			return undo(err)
		}
	}
	for _, p := range swapped {
		os.Remove(p + ".old")
	}
	return nil
}

// parseInitFlags reads the arguments after "init" into o and reports which answers were given, so the rest can be asked.
func parseInitFlags(args []string, out io.Writer) (o initOptions, given map[string]bool, err error) {
	fs := flag.NewFlagSet("open-net init", flag.ContinueOnError)
	fs.SetOutput(out)
	fs.Usage = func() {
		fmt.Fprintln(out, "usage: open-net init [-address HOST] [-port N] [-who open|friends] [-data memory|disk|FOLDER]")
		fmt.Fprintln(out, "                     [-format systemd|docker] [-out FOLDER] [-force]")
		fmt.Fprintln(out, "Asks for what you leave out, then writes a settings file and a systemd unit or Docker Compose snippet. See docs/public-server.md.")
		fs.PrintDefaults()
	}
	fs.StringVar(&o.address, "address", "", "the public host name or IP address players use to reach this server")
	fs.IntVar(&o.port, "port", hostDefaultPort, "the game port, TCP and UDP")
	fs.StringVar(&o.who, "who", whoOpen, "who may join: open (anyone who finds the address) or friends (a pass from you is needed)")
	fs.StringVar(&o.data, "data", dataMemory, "where scores are kept: memory (lost on restart), disk (the usual folder for the snippet), or a full path")
	fs.StringVar(&o.format, "format", formatSystemd, "the snippet to write: systemd or docker")
	fs.StringVar(&o.out, "out", "", "write the files into this folder (made with mode 0700 if missing); without it the settings and the snippet are printed")
	fs.BoolVar(&o.force, "force", false, "replace files that already exist in -out (never done without this flag)")
	if err = fs.Parse(args); err != nil {
		return o, nil, err
	}
	if fs.NArg() > 0 {
		return o, nil, fmt.Errorf("unexpected argument %q", fs.Arg(0))
	}
	given = map[string]bool{}
	fs.Visit(func(f *flag.Flag) { given[f.Name] = true })
	return o, given, nil
}

// ask prints a question and reads one line; an empty answer is def. It reports an end of input as an error.
func ask(in *bufio.Reader, out io.Writer, question, def string) (string, error) {
	if def != "" {
		fmt.Fprintf(out, "%s [%s]: ", question, def)
	} else {
		fmt.Fprintf(out, "%s: ", question)
	}
	line, err := in.ReadString('\n')
	if err != nil && (err != io.EOF || line == "") {
		if def != "" { // no input at all (a script): the default stands
			fmt.Fprintln(out)
			return def, nil
		}
		return "", errors.New("no answer to: " + question + " (give it as a flag, see open-net init -h)")
	}
	if line = strings.TrimSpace(line); line == "" {
		return def, nil
	}
	return line, nil
}

// runInit is `open-net init`; args are those after "init". It returns the exit status.
func runInit(args []string) int {
	return runInitWith(args, os.Stdin, os.Stdout, os.Stderr)
}

// runInitWith is runInit with its inputs and outputs given, for tests.
func runInitWith(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	o, given, err := parseInitFlags(args, stderr)
	if err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		fmt.Fprintf(stderr, "open-net init: %v\n", err)
		return 2
	}
	in := bufio.NewReader(stdin)
	fail := func(err error) int {
		fmt.Fprintf(stderr, "open-net init: %v\n", err)
		return 2
	}
	if !given["format"] {
		if o.format, err = ask(in, stdout, "Snippet to write, systemd or docker", formatSystemd); err != nil {
			return fail(err)
		}
	}
	if !given["address"] {
		if o.address, err = ask(in, stdout, "1. Public host name or IP address of this server", ""); err != nil {
			return fail(err)
		}
	}
	if !given["port"] {
		ans, err := ask(in, stdout, "2. Port (TCP and UDP)", strconv.Itoa(hostDefaultPort))
		if err != nil {
			return fail(err)
		}
		if o.port, err = strconv.Atoi(ans); err != nil {
			return fail(fmt.Errorf("the port must be a number from 1 to 65535, not %q", ans))
		}
	}
	if !given["who"] {
		if o.who, err = ask(in, stdout, "3. Who may join: open (anyone) or friends (a pass from you)", whoOpen); err != nil {
			return fail(err)
		}
	}
	if !given["data"] {
		if o.data, err = ask(in, stdout, "4. Where scores are kept: memory, disk, or a full path", dataMemory); err != nil {
			return fail(err)
		}
	}
	if o, err = o.validate(); err != nil {
		return fail(err)
	}
	files, err := plan(o)
	if err != nil {
		return fail(err)
	}
	if o.out == "" {
		for _, f := range files {
			if f.secret { // never shown; validate already refuses a friends-only server without -out
				continue
			}
			fmt.Fprintf(stdout, "# ---- %s ----\n%s\n", f.name, f.body)
		}
		fmt.Fprintf(stdout, "Printed only: nothing was written. Add -out FOLDER to write these files.\n")
		return 0
	}
	if err := writeFiles(o.out, files, o.force); err != nil {
		fmt.Fprintf(stderr, "open-net init: %v\n", err)
		return 1
	}
	fmt.Fprintf(stdout, "Wrote, each with mode 0600, into %s:\n", o.out)
	names := make([]string, 0, len(files))
	for _, f := range files {
		names = append(names, f.name)
	}
	sort.Strings(names)
	for _, n := range names {
		fmt.Fprintf(stdout, "  %s\n", n)
	}
	fmt.Fprintf(stdout, "\nPlayers add this server with: %s\n", joinLink(o.address, o.port, ""))
	if o.who == whoFriends {
		fmt.Fprintf(stdout, "Friends need a pass from you. Make one (valid for an hour, shown only here):\n  open-net pass -key %s\n", filepath.Join(o.out, signingName))
		fmt.Fprintf(stdout, "Keep %s private: it makes passes for your server. The public key file %s is the one the server reads.\n", signingName, keysFileName)
	}
	return 0
}
