//go:build !dot

package display

import (
	"image"
	"time"
)

// A frame gets an immutable copy of this strip, never an edit callback.
type accentStrip struct {
	letters string
	box     image.Rectangle
	at      image.Point
}

type heldAccent struct {
	strip  accentStrip
	lang   string
	since  time.Time
	page   pageID
	seq    uint64
	choose func(rune)
}
