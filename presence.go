package main

import (
	"time"

	"github.com/sirupsen/logrus"
)

// awayAfter is how long without input before the user is taken to have
// walked away, unless an app keeps the display awake.
const awayAfter = 5 * time.Minute

// away reports whether the user is away from the computer, when nothing is
// captured: the screen locked, or no input for awayAfter while no app (a
// video, a call) keeps the display awake. Never where Relapse cannot tell.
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
