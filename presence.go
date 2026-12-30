package main

import (
	"time"

	"github.com/sirupsen/logrus"
)

// awayAfter is the idle time before the user counts as away, unless the
// display is being kept awake.
const awayAfter = 5 * time.Minute

// away is true when the screen is locked, or idle for awayAfter with nothing
// (video, calls) keeping the display awake. False if we can't tell.
func (srv *server) away() bool {
	if srv.presence == nil {
		return false
	}
	away := srv.presence.Locked() ||
		time.Duration(srv.presence.IdleSeconds()*float64(time.Second)) >= awayAfter && !srv.presence.DisplayKeptAwake()
	if away != srv.wasAway {
		srv.wasAway = away
		if away {
			logrus.Info("away: not capturing")
		} else {
			logrus.Info("back: capturing")
		}
	}
	return away
}
