package main

import (
	"bytes"
	"flag"
	"log/slog"
	"os"
	"sort"
	"strings"
	"testing"
)

func TestEnvName(t *testing.T) {
	if got := envName("max-rooms"); got != "OPEN_NET_MAX_ROOMS" {
		t.Fatal(got)
	}
	if got := envName("v"); got != "OPEN_NET_V" {
		t.Fatal(got)
	}
	if got := oldEnvName("max-rooms"); got != "PSNR_MAX_ROOMS" {
		t.Fatal(got)
	}
}

func TestEnvValues(t *testing.T) {
	t.Cleanup(func() { envNotices = nil })
	t.Setenv("OPEN_NET_MAX_ROOMS", " 5 ")
	t.Setenv("OPEN_NET_RELAY", "true")
	t.Setenv("OPEN_NET_HTTP", "")
	if n, err := envInt("max-rooms", 1000); err != nil || n != 5 {
		t.Fatalf("int: %d %v", n, err)
	}
	if b, err := envBool("relay", false); err != nil || !b {
		t.Fatalf("bool: %v %v", b, err)
	}
	if got := envStr("http", "127.0.0.1:36101"); got != "" { // set but empty turns it off
		t.Fatalf("empty variable gave %q", got)
	}
	if got := envStr("log-file", "x"); got != "x" { // not set: default
		t.Fatalf("unset variable gave %q", got)
	}
}

func TestEnvBad(t *testing.T) {
	t.Cleanup(func() { envNotices = nil })
	t.Setenv("OPEN_NET_MAX_ROOMS", "lots")
	t.Setenv("PSNR_RELAY", "maybe")
	if _, err := envInt("max-rooms", 1); err == nil || !strings.Contains(err.Error(), "OPEN_NET_MAX_ROOMS") {
		t.Fatalf("bad number: %v", err)
	}
	if _, err := envBool("relay", false); err == nil || !strings.Contains(err.Error(), "PSNR_RELAY") {
		t.Fatalf("bad bool: %v", err)
	}
	// A bad new name is reported even when the old one parses.
	t.Setenv("PSNR_MAX_ROOMS", "5")
	if _, err := envInt("max-rooms", 1); err == nil || !strings.Contains(err.Error(), "OPEN_NET_MAX_ROOMS") {
		t.Fatalf("bad new over good old: %v", err)
	}
}

// TestEnvAlias covers the old PSNR_ names next to the new OPEN_NET_ ones.
func TestEnvAlias(t *testing.T) {
	for _, c := range []struct {
		name           string
		setNew, setOld bool
		newV, oldV     string
		want           string
		notice         string // "" for none
	}{
		{"new only", true, false, "a", "", "a", ""},
		{"old only", false, true, "", "b", "b", "old variable name"},
		{"both same", true, true, "c", "c", "c", ""},
		{"both differ", true, true, "d", "e", "d", "differ"},
		{"new empty", true, false, "", "", "", ""},
		{"old empty", false, true, "", "", "", "old variable name"},
		{"new empty, old set", true, true, "", "f", "", "differ"},
		{"neither", false, false, "", "", "def", ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			envNotices = nil
			t.Cleanup(func() { envNotices = nil })
			if c.setNew {
				t.Setenv("OPEN_NET_LOG_FILE", c.newV)
			}
			if c.setOld {
				t.Setenv("PSNR_LOG_FILE", c.oldV)
			}
			if got := envStr("log-file", "def"); got != c.want {
				t.Fatalf("got %q, want %q", got, c.want)
			}
			if c.notice == "" {
				if len(envNotices) != 0 {
					t.Fatalf("unexpected notice %+v", envNotices)
				}
				return
			}
			if len(envNotices) != 1 || !strings.Contains(envNotices[0].msg, c.notice) ||
				envNotices[0].old != "PSNR_LOG_FILE" || envNotices[0].new != "OPEN_NET_LOG_FILE" {
				t.Fatalf("notices %+v", envNotices)
			}
		})
	}
}

// TestNewOnlyEnv: a flag added after the rename reads only OPEN_NET_<FLAG>. The
// PSNR_ variable is ignored, even alone, with a notice naming both variables.
func TestNewOnlyEnv(t *testing.T) {
	for _, c := range []struct {
		name           string
		setNew, setOld bool
		newV, oldV     string
		want           bool
		notice         bool
	}{
		{"new only", true, false, "true", "", true, false},
		{"old only is ignored", false, true, "", "true", false, true},
		{"old bad value is ignored", false, true, "", "maybe", false, true},
		{"new false, old true", true, true, "false", "true", false, true},
		{"neither", false, false, "", "", false, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			envNotices = nil
			t.Cleanup(func() { envNotices = nil })
			if c.setNew {
				t.Setenv("OPEN_NET_TRUST_CF_CONNECTING_IP", c.newV)
			}
			if c.setOld {
				t.Setenv("PSNR_TRUST_CF_CONNECTING_IP", c.oldV)
			}
			got, err := envBool("trust-cf-connecting-ip", false)
			if err != nil || got != c.want {
				t.Fatalf("got %t, %v; want %t", got, err, c.want)
			}
			if !c.notice {
				if len(envNotices) != 0 {
					t.Fatalf("unexpected notice %+v", envNotices)
				}
				return
			}
			if len(envNotices) != 1 || !strings.Contains(envNotices[0].msg, "no old variable name") ||
				envNotices[0].old != "PSNR_TRUST_CF_CONNECTING_IP" || envNotices[0].new != "OPEN_NET_TRUST_CF_CONNECTING_IP" {
				t.Fatalf("notices %+v", envNotices)
			}
		})
	}
}

// TestRelayRateNoOldName: -relay-rate, -relay-rate-total and -relay-rate-room came after the rename, so a PSNR_ variable
// for any of them is ignored, with a notice, and the default stays.
func TestRelayRateNoOldName(t *testing.T) {
	for _, flag := range []string{"relay-rate", "relay-rate-total", "relay-rate-room"} {
		envNotices = nil
		t.Cleanup(func() { envNotices = nil })
		t.Setenv(oldEnvName(flag), "5")
		if got, err := envInt(flag, 77); err != nil || got != 77 {
			t.Fatalf("%s: got %d, %v from %s; want the default 77", flag, got, err, oldEnvName(flag))
		}
		if len(envNotices) != 1 || !strings.Contains(envNotices[0].msg, "no old variable name") {
			t.Fatalf("%s: notices %+v", flag, envNotices)
		}
	}
}

// TestRePSNAliases: after the open-net rename, RE_PSN_<FLAG> works for every flag (new-only ones too) when
// OPEN_NET_<FLAG> is not set, with a notice that names both variables and no value; OPEN_NET_ wins when both are set;
// RE_PSN_ is tried before PSNR_.
func TestRePSNAliases(t *testing.T) {
	t.Cleanup(func() { envNotices = nil })
	if got := rePSNEnvName("max-rooms"); got != "RE_PSN_MAX_ROOMS" {
		t.Fatal(got)
	}
	for _, flag := range []string{"max-rooms", "relay-rate-room"} { // an old flag and a new-only one
		envNotices = nil
		t.Setenv(rePSNEnvName(flag), "9")
		if got, err := envInt(flag, 1); err != nil || got != 9 {
			t.Fatalf("%s: got %d, %v from %s", flag, got, err, rePSNEnvName(flag))
		}
		if len(envNotices) != 1 || envNotices[0].old != rePSNEnvName(flag) || envNotices[0].new != envName(flag) ||
			!strings.Contains(envNotices[0].msg, "until 1.0") {
			t.Fatalf("%s: notices %+v", flag, envNotices)
		}
		envNotices = nil
		t.Setenv(envName(flag), "4")
		if got, err := envInt(flag, 1); err != nil || got != 4 {
			t.Fatalf("%s: new name lost to the alias: %d %v", flag, got, err)
		}
		if len(envNotices) != 1 || !strings.Contains(envNotices[0].msg, "differ") {
			t.Fatalf("%s: differing notice %+v", flag, envNotices)
		}
	}
	envNotices = nil
	t.Setenv("RE_PSN_MAX_CONNS", "7")
	t.Setenv("PSNR_MAX_CONNS", "8")
	if got, err := envInt("max-conns", 1); err != nil || got != 7 {
		t.Fatalf("RE_PSN_ before PSNR_: got %d %v", got, err)
	}
}

// TestNewOnlyEnvLists: scripts/check-deploy.sh leaves the same flags out of the
// example's deprecated names as newOnlyEnv leaves out of lookupEnv.
func TestNewOnlyEnvLists(t *testing.T) {
	b, err := os.ReadFile("../scripts/check-deploy.sh")
	if err != nil {
		t.Fatal(err)
	}
	var script []string
	for _, line := range strings.Split(string(b), "\n") {
		if v, ok := strings.CutPrefix(line, "newonly="); ok {
			script = strings.Fields(strings.Trim(v, `"`))
		}
	}
	var want []string
	for f := range newOnlyEnv {
		want = append(want, strings.TrimPrefix(envName(f), "OPEN_NET_"))
	}
	sort.Strings(script)
	sort.Strings(want)
	if strings.Join(script, " ") != strings.Join(want, " ") {
		t.Fatalf("scripts/check-deploy.sh newonly=%v, server/config.go newOnlyEnv=%v", script, want)
	}
}

// TestEnvNoticeHidesValue: the notices name the variables but never print what they hold.
func TestEnvNoticeHidesValue(t *testing.T) {
	envNotices = nil
	t.Cleanup(func() { envNotices = nil })
	const secret = "s3cret-token-value"
	t.Setenv("PSNR_HTTP_TOKEN", secret)
	t.Setenv("OPEN_NET_LOG_FILE", secret+"-new")
	t.Setenv("PSNR_LOG_FILE", secret+"-old")
	envStr("http-token", "")
	envStr("log-file", "")
	for _, format := range []string{"text", "json"} {
		saved := envNotices
		var buf bytes.Buffer
		logEnvNotices(newLogger(&buf, slog.LevelInfo, format))
		envNotices = saved
		out := buf.String()
		if strings.Contains(out, "s3cret") {
			t.Fatalf("%s log shows the value: %s", format, out)
		}
		for _, want := range []string{"PSNR_HTTP_TOKEN", "OPEN_NET_HTTP_TOKEN", "PSNR_LOG_FILE", "OPEN_NET_LOG_FILE", "WARN"} {
			if !strings.Contains(out, want) {
				t.Fatalf("%s log lacks %s: %s", format, want, out)
			}
		}
	}
}

// TestFlagBeatsEnv: a flag on the command line wins over both names.
func TestFlagBeatsEnv(t *testing.T) {
	t.Cleanup(func() { envNotices = nil })
	t.Setenv("OPEN_NET_MAX_ROOMS", "5")
	t.Setenv("PSNR_MAX_ROOMS", "6")
	t.Setenv("OPEN_NET_LOG_LEVEL", "warn")
	t.Setenv("PSNR_LOG_LEVEL", "error")
	n, err := envInt("max-rooms", 1000)
	if err != nil {
		t.Fatal(err)
	}
	fs := flag.NewFlagSet("t", flag.ContinueOnError)
	rooms := fs.Int("max-rooms", n, "")
	level := fs.String("log-level", envStr("log-level", "info"), "")
	if err := fs.Parse([]string{"-max-rooms", "7", "-log-level", "debug"}); err != nil {
		t.Fatal(err)
	}
	if *rooms != 7 || *level != "debug" {
		t.Fatalf("got %d %s", *rooms, *level)
	}
}

func TestListenAddrs(t *testing.T) {
	for _, c := range []struct{ addr, tcp, udp, wantT, wantU string }{
		{":36100", "", "", ":36100", ":36100"},
		{":36100", ":1", "", ":1", ":36100"},
		{":36100", "", ":2", ":36100", ":2"},
		{":36100", ":1", ":2", ":1", ":2"},
	} {
		if gt, gu := listenAddrs(c.addr, c.tcp, c.udp); gt != c.wantT || gu != c.wantU {
			t.Fatalf("%+v: got %s %s", c, gt, gu)
		}
	}
}
