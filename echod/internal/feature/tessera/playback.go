package tessera

import (
	"image/color"
	"time"
)

// Playback is information already sent with a media tile. The picture
// remains a cache key, never an arbitrary URL from a title or subtitle.
type Playback struct {
	Title, Artist, Album, State string
	Auto, Full                  bool
	Previous, Play, Next        bool
	Duration, Position          int
	Updated                     int64
	Tint                        [2]color.RGBA
	Controls                    *PlayerControls `json:"-"`
}

// CurrentPlayer checks a player's capabilities again on release. Only
// read the originating tile, even when a slider generates frequent events.
func CurrentPlayer(i int, entity, revision string) (Placed, bool) {
	s := current.Load()
	if s == nil {
		return Placed{}, false
	}
	_, t, rev, ok := s.tile(i, entity, time.Now())
	if !ok || rev != revision {
		return Placed{}, false
	}
	p := describe(t, tileOptions(t), screenLang())
	return p, p.Media != nil && !p.Passive
}

func playback(t Tile, o options, a map[string]any, lang string) *Playback {
	x := attrs(t.X)
	p := &Playback{
		State: stateWords(lang, "media_player", t.State),
		Auto:  o.Sub == "" || o.Sub == "auto", Full: o.Size == "full",
		Previous: feature(a, 16, true), Next: feature(a, 32, true),
		Play:     feature(a, 16384, true),
		Position: -1,
	}
	p.Controls = t.playerControls(o, a, x)
	if t.State == "playing" {
		p.Play = feature(a, 1, true) // pause
	}
	if t.State != "playing" && t.State != "paused" && t.State != "buffering" && t.State != "idle" {
		return p
	}
	p.Tint = playerTint(str(x, "g"))
	p.Title, p.Artist, p.Album = str(a, "media_title"), str(a, "media_artist"), str(x, "album")
	if n, ok := num(x, "dur"); ok && n > 0 && n <= 10000000 {
		p.Duration = int(n)
	}
	if n, ok := num(x, "pos"); ok && n >= 0 && n <= 10000000 {
		p.Position = int(n)
	}
	if n, ok := num(x, "at"); ok && n > 0 && n < 1e11 {
		p.Updated = int64(n)
	}
	return p
}

// Elapsed omits a timeline if either end is missing. A late frame or
// future time from another clock cannot take it past either end.
func (p *Playback) Elapsed(now time.Time, playing bool) (int, bool) {
	if p == nil || p.Duration <= 0 || p.Position < 0 {
		return 0, false
	}
	seconds := int64(p.Position)
	if playing && p.Updated > 0 && now.Unix() > p.Updated {
		seconds += now.Unix() - p.Updated
	}
	return int(min(int64(p.Duration), seconds)), true
}

// Allows reports the three discrete transport keys known to the client.
func (p *Playback) Allows(key string) bool {
	if p == nil {
		return false
	}
	switch key {
	case "prev":
		return p.Previous
	case "play":
		return p.Play
	case "next":
		return p.Next
	}
	return false
}
