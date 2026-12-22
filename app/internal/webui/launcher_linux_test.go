package webui

import (
	"context"
	"errors"
	"os"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/undecuple/open-net/app/internal/addlink"
	"github.com/undecuple/open-net/app/internal/games"
	"github.com/undecuple/open-net/app/internal/launch"
)

func TestLauncherRestartThroughPlay(t *testing.T) {
	f, rec := playFixture(t)
	prog := makeProgram(t, "recomplauncher")
	args := []string{"--play", "demo"}
	callUI(t, f, f.token, "/api/games/add", gameBody("G", prog, args), 200)
	var owner atomic.Value
	owner.Store(":1.43")
	f.server.launcherOwner = func(_ context.Context, name string) (string, error) {
		if name != "com.recomplauncher.app.SingleInstance" {
			return "", errors.New("wrong service")
		}
		if rec.count()%2 == 1 {
			return "", nil
		}
		return owner.Load().(string), nil
	}
	body := rowPlay(t, f, "G", prog)
	confirm := pressPlay(t, f, body, 200)
	if confirm.Confirm == "" || confirm.Restart != "" {
		t.Fatal("the program confirmation must come first")
	}
	body["confirm"] = confirm.Confirm
	prompt := pressPlay(t, f, body, 200)
	if prompt.Restart == "" || prompt.Games != nil || rec.count() != 0 {
		t.Fatal("must ask for a separate restart without starting anything")
	}
	delete(body, "confirm")
	// Replacing the running instance must invalidate consent.
	body["restart"] = prompt.Restart
	owner.Store(":1.45")
	pressPlay(t, f, body, 400)
	if rec.count() != 0 {
		t.Fatal("a new launcher received a stale quit")
	}
	delete(body, "restart")
	body["restart"] = pressPlay(t, f, body, 200).Restart
	t.Setenv("PSNR_ROOM", "42")
	if got := pressPlay(t, f, body, 200); got.Games == nil || rec.count() != 2 {
		t.Fatalf("expected graceful quit, then Play, got %d starts", rec.count())
	}
	stop, play := rec.runs[0], rec.last()
	if stop.Program != prog || !slices.Equal(stop.Args, []string{"--quit"}) || !slices.Equal(play.Args, args) || play.Program != prog {
		t.Fatalf("unexpected commands: %v %v", stop.Args, play.Args)
	}
	if !slices.Contains(play.Env, "PSNR_SERVER=play.example.org:36100") || !slices.Contains(play.Env, "PSNR_TITLE=NPWR00860_00") || slices.Contains(play.Env, "PSNR_ROOM=42") {
		t.Fatal("the new instance needs the checked values only")
	}
	pressPlay(t, f, body, 400)
	if rec.count() != 2 {
		t.Fatal("replayed the restart response")
	}
	// A fresh invitation is only passed to the new instance. The command
	// asking the previous launcher to exit has no need for the room number.
	j := addlink.Join{Server: "play.example.org:36100", Title: "NPWR00860_00", Room: "73"}
	f.server.mu.Lock()
	f.server.preselect = &j
	f.server.mu.Unlock()
	delete(body, "restart")
	body["link"], body["room"] = true, j.Room
	body["restart"] = pressPlay(t, f, body, 200).Restart
	pressPlay(t, f, body, 200)
	if rec.count() != 4 || !slices.Contains(rec.last().Env, "PSNR_ROOM=73") {
		t.Fatal("the restarted game did not receive the selected room")
	}
	for _, kv := range rec.runs[2].Env {
		if strings.HasPrefix(kv, "PSNR_") {
			t.Fatal("the quit command received connection settings")
		}
	}
}

// The launcher may update itself while it quits. Play must check the
// executable again after the quit and refuse to start a replaced file.
func TestLauncherRestartRechecksProgramAfterQuit(t *testing.T) {
	f, rec := playFixture(t)
	prog := makeProgram(t, "recomplauncher")
	callUI(t, f, f.token, "/api/games/add", gameBody("G", prog, []string{"--play", "demo"}), 200)
	f.server.launcherOwner = func(context.Context, string) (string, error) {
		if rec.count() == 0 {
			return ":1.43", nil
		}
		// The quit has been sent. Replace the executable before it exits.
		if err := os.WriteFile(prog, []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
			return "", err
		}
		return "", nil
	}
	body := rowPlay(t, f, "G", prog)
	body["confirm"] = pressPlay(t, f, body, 200).Confirm
	prompt := pressPlay(t, f, body, 200)
	if prompt.Restart == "" || rec.count() != 0 {
		t.Fatal("missing restart prompt")
	}
	delete(body, "confirm")
	body["restart"] = prompt.Restart
	if got := string(callUI(t, f, f.token, "/api/games/play", body, 400)); !strings.Contains(got, "changed") {
		t.Fatalf("replaced launcher: %s", got)
	}
	if rec.count() != 1 || !slices.Equal(rec.last().Args, []string{"--quit"}) {
		t.Fatalf("only the quit may run, got %d starts", rec.count())
	}
}

func TestLauncherRestartIsBoundToTargetAndTimesOut(t *testing.T) {
	errBus := errors.New("synthetic bus failure")
	for _, what := range []string{"room", "changed owner", "expired", "stuck", "bus error", "quit refused", "program changed"} {
		t.Run(what, func(t *testing.T) {
			args := []string{"run", "com.recomplauncher.RecompLauncher", "--play", "demo"}
			cmd := launch.Command{Program: "/usr/bin/flatpak", Args: slices.Clone(args)}
			q := playRequest{Program: cmd.Program, Server: "game.example:36100", Title: "NPWR00001_00", Room: "16", Link: true}
			stamp := games.Stamp{Path: cmd.Program}
			stopped := false
			s := &Server{}
			s.launcherOwner = func(context.Context, string) (string, error) {
				if stopped && what == "changed owner" {
					return ":1.2", nil
				}
				if stopped && what == "bus error" {
					return "", errBus
				}
				return ":1.1", nil
			}
			s.start = func(c launch.Command) error {
				if stopped || !slices.Equal(c.Args, []string{"run", "com.recomplauncher.RecompLauncher", "--quit"}) {
					t.Fatalf("unexpected command: %v", c.Args)
				}
				stopped = true
				if what == "quit refused" {
					return errors.New("refused")
				}
				return nil
			}
			token, err := s.prepareLauncher(context.Background(), q, stamp, cmd)
			if err != nil || token == "" || stopped {
				t.Fatal("missing restart prompt")
			}
			q.Restart = token
			switch what {
			case "room":
				q.Room = "17"
			case "program changed":
				stamp.Size++
			case "expired":
				s.restart.expires = time.Now().Add(-time.Second)
			}
			ctx, cancel := context.WithTimeout(context.Background(), 400*time.Millisecond)
			defer cancel()
			_, err = s.prepareLauncher(ctx, q, stamp, cmd)
			mustStop := what == "stuck" || what == "changed owner" || what == "bus error" || what == "quit refused"
			if stopped != mustStop || !slices.Equal(args, cmd.Args) {
				t.Fatalf("err=%v stopped=%v args=%v", err, stopped, cmd.Args)
			}
			// Each case must end for its own reason, not merely with some error.
			var named bool
			switch what {
			case "room", "changed owner", "expired", "program changed":
				named = errors.Is(err, errRestartChanged)
			case "bus error":
				named = errors.Is(err, errBus)
			case "quit refused":
				named = err != nil && err.Error() == "RecompLauncher could not be asked to close. Quit it from the tray and try again"
			case "stuck":
				// The caller's deadline ends the wait while the launcher keeps its bus name.
				named = err != nil && err.Error() == "RecompLauncher is still open. Finish any active games, quit it from the tray and try again" &&
					errors.Is(ctx.Err(), context.DeadlineExceeded)
			}
			if !named {
				t.Fatalf("%s: wrong error: %v (ctx: %v)", what, err, ctx.Err())
			}
		})
	}
}
