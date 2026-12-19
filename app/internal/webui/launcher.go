package webui

import (
	"context"
	"crypto/rand"
	"errors"
	"time"

	"github.com/undecuple/open-net/app/internal/games"
	"github.com/undecuple/open-net/app/internal/launch"
)

// Only the serialized Play action touches this one-use, in-memory confirmation.
// A new launch request supersedes any unanswered restart prompt.
type launcherRestart struct {
	token, owner string
	request      playRequest
	stamp        games.Stamp
	expires      time.Time
}

var errRestartChanged = errors.New("RecompLauncher or the selected game changed. Review the server and press Play again")

// The Linux launcher forwards a catalog ID to an existing instance but drops
// the new PSNR_* environment. Ask before using its own --quit command, then
// wait for it to release its session name before starting the checked game.
func (s *Server) prepareLauncher(ctx context.Context, q playRequest, stamp games.Stamp, cmd launch.Command) (string, error) {
	pending := s.restart
	s.restart = nil
	service := launch.RecompService(cmd.Program, cmd.Args)
	if service == "" {
		if q.Restart != "" {
			return "", errRestartChanged
		}
		return "", nil
	}
	owner, err := s.launcherOwner(ctx, service)
	if err != nil {
		return "", err
	}
	token := q.Restart
	q.Confirm, q.Restart = "", ""
	if token == "" {
		if owner == "" {
			return "", nil
		}
		s.restart = &launcherRestart{rand.Text(), owner, q, stamp, time.Now().Add(2 * time.Minute)}
		return s.restart.token, nil
	}
	if pending == nil || pending.token != token || pending.owner != owner ||
		pending.request != q || pending.stamp != stamp || time.Now().After(pending.expires) {
		return "", errRestartChanged
	}
	if ctx.Err() != nil {
		return "", ctx.Err()
	}
	// Keep the Flatpak prefix, if present. Never mutate the saved argument list.
	cmd.Args = append(append([]string(nil), cmd.Args[:len(cmd.Args)-2]...), "--quit")
	cmd.Env = launch.WithoutPSNR(cmd.Env)
	if err := s.start(cmd); err != nil {
		return "", errors.New("RecompLauncher could not be asked to close. Quit it from the tray and try again")
	}
	wait, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	tick := time.NewTicker(150 * time.Millisecond)
	defer tick.Stop()
	for {
		select {
		case <-wait.Done():
			return "", errors.New("RecompLauncher is still open. Finish any active games, quit it from the tray and try again")
		case <-tick.C:
			current, err := s.launcherOwner(wait, service)
			if err != nil {
				return "", err
			}
			if current == "" {
				return "", wait.Err()
			}
			if current != owner {
				return "", errRestartChanged
			}
		}
	}
}
