package main

import "testing"

type fakePresence struct {
	idle   float64
	awake  bool
	locked bool
}

func (f *fakePresence) IdleSeconds() float64   { return f.idle }
func (f *fakePresence) DisplayKeptAwake() bool { return f.awake }
func (f *fakePresence) Locked() bool           { return f.locked }

func TestAway(t *testing.T) {
	if (&server{}).away() {
		t.Error("away where Relapse cannot tell")
	}
	for _, c := range []struct {
		name string
		p    fakePresence
		want bool
	}{
		{"typing", fakePresence{idle: 2}, false},
		{"reading, under five minutes", fakePresence{idle: 299}, false},
		{"gone five minutes", fakePresence{idle: 300}, true},
		{"watching a video", fakePresence{idle: 1800, awake: true}, false},
		{"locked", fakePresence{idle: 1, locked: true}, true},
		{"locked during a video", fakePresence{idle: 1800, awake: true, locked: true}, true},
	} {
		p := c.p
		if got := (&server{presence: &p}).away(); got != c.want {
			t.Errorf("%s: away %v, want %v", c.name, got, c.want)
		}
	}
}
