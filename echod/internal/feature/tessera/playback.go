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
	Muted                       bool `json:"-"`
	Duration, Position          int
	Updated                     int64
	Tint                        [2]color.RGBA
	Controls                    *PlayerControls `json:"-"`
	Following                   bool            `json:"-"`
	Outputs                     *SpeakerMenu    `json:"-"`
	UntimedSince                time.Time       `json:"-"`
}

func (t *Tile) clearPlayer() {
	t.playerFrame = 0
	t.outputs = nil
	t.untimedAt = time.Time{}
}

// Cover and standard use the same full-page player. Only supply its
// default rows for a normal card tap with no explicit controls on the
// wire. A custom press or an explicit "none" must stay in charge.
func (p *Placed) fullPlayerRows(t Tile, o options) []string {
	switch t.State {
	case "playing", "paused", "buffering", "idle", "on":
	default:
		return nil
	}
	if t.Entity == "media_player.all" {
		return nil
	}
	if o.Controls != "" || !p.Detail || o.isPress(t) || o.Ask || o.Guard != "" || len(o.Act) != 0 || o.Inline == "slider" {
		return p.Controls
	}
	switch o.Display {
	case "", "standard", "cover":
		return []string{"playback", "volume"}
	}
	return nil
}

// A missing duration does not identify radio. Video and a song still
// waiting for metadata can arrive in the same shape. Wait on one title
// from a complete report and leave idle and known video players alone.
func untimedStart(t Tile, prior *Tile) time.Time {
	if t.State != "playing" || domain(t.Entity) != "media_player" {
		return time.Time{}
	}
	if _, hasDuration := attrs(t.X)["dur"]; hasDuration {
		return time.Time{}
	}
	a := attrs(t.A)
	title := str(a, "media_title")
	if class := str(a, "device_class"); title == "" || class != "" && class != "speaker" {
		return time.Time{}
	}
	switch str(a, "media_content_type") {
	case "", "music", "audio", "radio":
	default:
		return time.Time{}
	}
	if prior != nil && !prior.untimedAt.IsZero() && title == str(attrs(prior.A), "media_title") {
		return prior.untimedAt
	}
	return time.Now()
}

// Untimed is a playing status only, never grounds for a seek action.
// Allow two dashboard frame intervals for duration metadata to follow.
func (p *Playback) Untimed(now time.Time) bool {
	return p != nil && p.Duration == 0 && !p.UntimedSince.IsZero() && now.Sub(p.UntimedSince) >= 2*time.Second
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

func playback(t Tile, o options, a, x map[string]any, lang string) *Playback {
	p := &Playback{
		State: stateWords(lang, "media_player", t.State),
		Auto:  o.Sub == "" || o.Sub == "auto", Full: o.Size == "full",
		Previous: feature(a, 16, true), Next: feature(a, 32, true),
		Play:     feature(a, 16384, true),
		Position: -1,
	}
	p.Controls = t.playerControls(o, a, x)
	p.Following, p.Outputs = t.following, t.speakerMenu(o)
	if t.State == "playing" {
		p.Play = feature(a, 1, true) // pause
		if t.playerFrame != 0 && t.linked {
			p.UntimedSince = t.untimedAt
		}
	}
	if p.Following {
		p.Previous, p.Play, p.Next = false, false, false
	}
	if t.State != "playing" && t.State != "paused" && t.State != "buffering" && t.State != "idle" {
		return p
	}
	p.Muted, _ = a["is_volume_muted"].(bool)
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
