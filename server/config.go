package main

// Every flag can also be set from the environment as OPEN_NET_<FLAG>, with the
// dashes as underscores (-max-rooms is OPEN_NET_MAX_ROOMS). Two older names
// still work when the new one is not set, until 1.0: RE_PSN_<FLAG> (the name
// before the open-net rename) and, for flags older than the re-psn rename,
// PSNR_<FLAG>. A flag on the command line wins over all of them. A variable
// that does not parse stops the server at start instead of being ignored.

import (
	"fmt"
	"log/slog"
	"os"
	"strconv"
	"strings"

	"github.com/sp00nznet/psnr/server/store"
)

func envName(flag string) string {
	return "OPEN_NET_" + strings.ToUpper(strings.ReplaceAll(flag, "-", "_"))
}

// oldEnvName is the name before the re-psn rename (PSNR_), still read as an
// alias for flags older than it.
func oldEnvName(flag string) string {
	return "PSNR_" + strings.ToUpper(strings.ReplaceAll(flag, "-", "_"))
}

// rePSNEnvName is the name before the open-net rename (RE_PSN_), still read as
// an alias for every flag until 1.0.
func rePSNEnvName(flag string) string {
	return "RE_PSN_" + strings.ToUpper(strings.ReplaceAll(flag, "-", "_"))
}

// envAliases are the old names read for flag when OPEN_NET_<FLAG> is not set,
// newest first.
func envAliases(flag string) []string {
	if newOnlyEnv[flag] {
		return []string{rePSNEnvName(flag)}
	}
	return []string{rePSNEnvName(flag), oldEnvName(flag)}
}

// envNotice is a warning about an old variable name. It holds names only,
// never a value: some of these variables carry tokens.
type envNotice struct{ msg, old, new string }

// envNotices collects the notices while the flags are read, before the logger
// exists; logEnvNotices writes them once it does.
var envNotices []envNotice

// newOnlyEnv lists flags added after the re-psn rename. They never had a PSNR_
// name, so that name is not read for them: a stray old-style variable must not
// turn one on. They do have a RE_PSN_ name. scripts/check-deploy.sh keeps the
// same list (TestNewOnlyEnvLists).
var newOnlyEnv = map[string]bool{
	"trust-cf-connecting-ip": true,
	"relay-rate":             true,
	"relay-rate-total":       true,
	"relay-rate-room":        true,
	"metrics":                true,
	"xlive":                  true,
	"dev-titles":             true,
	"max-room-members":       true,
	"http-addr-file":         true,
	"max-scores-per-addr":    true,
	"max-scores-per-name":    true,
	"max-rooms-per-addr":     true,
}

// lookupEnv returns the variable for flag and the name it came from:
// OPEN_NET_<FLAG> if set (even empty), else the first set alias (RE_PSN_<FLAG>,
// then PSNR_<FLAG> for a flag older than the re-psn rename).
func lookupEnv(flag string) (string, string, bool) {
	name := envName(flag)
	v, ok := os.LookupEnv(name)
	if newOnlyEnv[flag] {
		if old := oldEnvName(flag); envSet(old) {
			envNotices = append(envNotices, envNotice{"this setting has no old variable name (PSNR_); ignoring that one", old, name})
		}
	}
	for _, alias := range envAliases(flag) {
		av, aok := os.LookupEnv(alias)
		if !aok {
			continue
		}
		if ok {
			if av != v {
				envNotices = append(envNotices, envNotice{"both the new and an old variable are set and differ; using the new one", alias, name})
			}
			continue
		}
		envNotices = append(envNotices, envNotice{"old variable name; it works until 1.0, rename it when convenient", alias, name})
		return av, alias, true
	}
	return v, name, ok
}

func envSet(name string) bool {
	_, ok := os.LookupEnv(name)
	return ok
}

func logEnvNotices(l *slog.Logger) {
	for _, n := range envNotices {
		l.Warn(n.msg, "old", n.old, "new", n.new)
	}
	envNotices = nil
}

// envStr returns the variable for flag, or def when it is not set.
func envStr(flag, def string) string {
	if v, _, ok := lookupEnv(flag); ok {
		return v
	}
	return def
}

func envInt(flag string, def int) (int, error) {
	v, name, ok := lookupEnv(flag)
	if !ok {
		return def, nil
	}
	n, err := strconv.Atoi(strings.TrimSpace(v))
	if err != nil {
		return 0, fmt.Errorf("%s: not a number", name)
	}
	return n, nil
}

func envBool(flag string, def bool) (bool, error) {
	v, name, ok := lookupEnv(flag)
	if !ok {
		return def, nil
	}
	b, err := strconv.ParseBool(strings.TrimSpace(v))
	if err != nil {
		return false, fmt.Errorf("%s: not true or false", name)
	}
	return b, nil
}

// listenAddrs picks the TCP and UDP addresses: -tcp-addr and -udp-addr when
// set, else -addr for both.
func listenAddrs(addr, tcp, udp string) (string, string) {
	if tcp == "" {
		tcp = addr
	}
	if udp == "" {
		udp = addr
	}
	return tcp, udp
}

// setting is a value with the name it was read under (-db, OPEN_NET_DB,
// PSNR_DB), for errors that name the setting but not its value.
type setting struct {
	val, name string
	set       bool
}

// lookupSetting reads flag from the environment, then lets the command line
// win. The flag's own default stays fixed so -h never shows the variable:
// -db can hold a password and -http-token is one.
func lookupSetting(flag, val string, onCmdLine bool) setting {
	v, name, ok := lookupEnv(flag)
	if onCmdLine {
		return setting{val, "-" + flag, true}
	}
	return setting{v, name, ok}
}

// dbSetting returns the storage setting (-db, or the contents of the file
// -db-file names) and the name to put in its errors. Neither error nor name
// holds the setting or the file's contents; only the file's path.
func dbSetting(db, file setting) (string, string, error) {
	switch {
	case db.set && file.set:
		return "", "", fmt.Errorf("%s and %s are both set: use one", db.name, file.name)
	case file.set:
		b, err := os.ReadFile(file.val)
		if err != nil {
			reason := "error"
			if pe, ok := err.(*os.PathError); ok {
				reason = pe.Err.Error()
			}
			return "", "", fmt.Errorf("%s: could not read the file %q: %s", file.name, file.val, reason)
		}
		return string(b), file.name + " (the file's contents)", nil
	case db.set:
		return db.val, db.name, nil
	}
	return "off", "-db", nil
}

// Defaults for -max-scores-per-addr and -max-scores-per-name. Normal play is far below both: a player who sets a score
// on every board of a title with 200 boards holds 200 entries, and a household or LAN party of 20 such players on one
// address adds 4000. One address alone stays well below the whole store (100000 entries, 1000 titles).
const (
	defaultScoresPerAddr = 5000
	defaultScoresPerName = 2000
)

// scoreLimits are the store's limits with the two settings applied. perAddr 0 turns off both per-address limits.
func scoreLimits(perAddr, perName int) store.Limits {
	l := store.DefaultLimits()
	l.NewPerSource, l.EntriesPerName = perAddr, perName
	if perAddr == 0 {
		l.TitlesPerSource = 0
	}
	return l
}

// openStore opens the score store the settings name, with the limits l.
func openStore(db, file setting, l store.Limits) (store.Store, error) {
	v, name, err := dbSetting(db, file)
	if err != nil {
		return nil, err
	}
	st, err := store.OpenWith(v, l)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", name, err)
	}
	return st, nil
}

// Parse this flag after selection so neither flag.Parse nor -h can print its
// environment/command-line value in an error or default. Only its name leaves
// this function. Command-line and new-name precedence apply before validation.
func parseUDPRate(s setting) (int, error) {
	if !s.set {
		return defaultUDPRate, nil
	}
	n, err := strconv.Atoi(strings.TrimSpace(s.val))
	if err != nil {
		return 0, fmt.Errorf("%s: not a number", s.name)
	}
	if n < 0 {
		return 0, fmt.Errorf("%s must be zero or positive", s.name)
	}
	return n, nil
}
