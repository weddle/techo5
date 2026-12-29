//go:build !dot && !spot

package display

import (
	"image"

	"github.com/HuskerMinion/techo5/echod/internal/feature/tessera"
)

// One remote, one control surface. The command names belong to the sender
// and remain on the hit targets, even where a key is missing.
func (r *paint) tessRemoteCard(p *tessera.Panel, rev string, pal dashPal) {
	c := tessInfo{paint: r, p: p, rev: rev, pal: pal, gap: max(5, min(20, min(r.w, r.h)/58))}
	t := p.Tile
	var keys []infoKey
	if k := t.Keys["toggle"]; len(k) > 0 {
		keys = append(keys, infoKey{id: k[0].ID, icon: k[0].Icon, active: k[0].Lit})
	}
	switch {
	case len(t.Commands) > 0:
		c.remotePad(c.header(t.Name, keys...), t.Commands)
	case len(t.Choices) > 0:
		c.remoteActivities(c.header(t.Name, keys...))
	default:
		b := c.header(t.Name)
		label := min(86, b.Dy()/4)
		side := min(330, b.Dx()*2/3, (b.Dy()-label)*4/5)
		x, y := (r.w-side)/2, (b.Min.Y+b.Max.Y-side-label)/2
		at := image.Rect(x, y, x+side, y+side)
		if len(keys) > 0 {
			c.remoteButton(at, keys[0])
		}
		r.tessLine(image.Rect(b.Min.X, at.Max.Y, b.Max.X, at.Max.Y+label), t.Value, min(43, label/2), true, pal.text)
	}
	r.setDash(c.zones, r.h)
}

func (c *tessInfo) remoteButton(at image.Rectangle, k infoKey) {
	bg, fg := lerp(c.pal.card, c.pal.sub, .12), c.pal.text
	if k.active {
		bg, fg = c.pal.accent, c.pal.bg
	}
	bg = c.pressTinted(c.press.on && c.press.at.In(at), bg, fg)
	c.roundFill(at, float64(at.Dy())/2, bg, bg)
	c.tessKeyIcon(k.icon, at, at.Dy()/2, fg)
	c.hit(at, k.id)
}

func (c *tessInfo) remoteActivities(b image.Rectangle) {
	t := c.p.Tile
	width := min(b.Dx(), max(440, min(930, c.w*3/5)))
	b.Min.X = (c.w - width) / 2
	b.Max.X = b.Min.X + width
	pad := min(10, c.gap)
	h := max(40, min(78, c.h/13))
	per := max(1, (b.Dy()-2*pad)/h)
	if len(t.Choices) > per {
		per = max(1, (b.Dy()-2*pad-max(28, min(64, c.h/14))-c.gap)/h)
	}
	b, lo, hi := c.pager(b, len(t.Choices), per)
	y := (b.Min.Y + b.Max.Y - (hi-lo)*h) / 2
	c.card(image.Rect(b.Min.X, y-pad, b.Max.X, y+(hi-lo)*h+pad), float64(min(28, h/3)), c.pal.card)
	for _, activity := range t.Choices[lo:hi] {
		at := image.Rect(b.Min.X+pad, y, b.Max.X-pad, y+h)
		bg, fg := c.pal.card, c.pal.text
		active := activity.Value == t.Selected
		if active {
			bg = lerp(bg, c.pal.accent, .23)
		}
		bg = c.pressTinted(c.press.on && c.press.at.In(at), bg, fg)
		c.roundFill(at, float64(c.gap), bg, bg)
		text := at
		text.Min.X += max(8, h/4)
		text.Max.X -= h
		if active {
			c.tessKeyIcon("check", image.Rect(text.Max.X, y, at.Max.X, at.Max.Y), h/2, tessLegible(c.pal.accent, bg, c.pal))
		}
		c.tessLabel(text, activity.Label, min(34, h/2), active, fg, false)
		c.hit(at, "activity:"+activity.Value)
		y += h
	}
}

func (c *tessInfo) remotePad(b image.Rectangle, commands []tessera.ControlKey) {
	var pad [5]tessera.ControlKey
	var extra []tessera.ControlKey
	var leftSide, rightSide bool
	for _, k := range commands {
		if k.Position >= 0 && k.Position < len(pad) {
			pad[k.Position] = k
		} else if k.Position >= 5 && k.Position < 11 {
			extra = append(extra, k)
			leftSide = leftSide || k.Position < 8
			rightSide = rightSide || k.Position >= 8
		}
	}
	gap := c.gap
	// Try the side stacks and a strip below the pad. Reserve a real
	// button for each offered key and choose the larger directional ring.
	diam := min(680, b.Dy(), (b.Dx()-gap*2)*3/5)
	side := min(156, (diam-2*gap)/3, (b.Dx()-diam)/2-gap)
	height := diam
	if n := len(extra); n > 0 {
		rows := 1
		if n > 3 && (b.Dx()+gap)/n-gap < min(76, b.Dy()/6) {
			rows = 2
		}
		cols := (n + rows - 1) / rows
		key := min(140, (b.Dx()+gap)/cols-gap, b.Dy()/(3+rows)-gap)
		under := min(680, b.Dx(), b.Dy()-rows*(key+gap))
		if key >= 28 && (under > diam || side < 28) {
			side, diam = key, under
			height = diam + rows*(side+gap)
		}
	}
	x, y := (b.Min.X+b.Max.X-diam)/2, (b.Min.Y+b.Max.Y-height)/2
	column := max(gap, min((b.Dx()-diam)/2-side, diam/7))
	if height == diam && leftSide != rightSide {
		if leftSide {
			x += (side + column) / 2
		} else {
			x -= (side + column) / 2
		}
	}
	c.remoteRing(image.Rect(x, y, x+diam, y+diam), pad)
	for j, k := range extra {
		var left, top int
		if height == diam {
			left = x - column - side
			if k.Position >= 8 {
				left = x + diam + column
			}
			row := (k.Position - 5) % 3
			top = y + row*(diam-side)/2
		} else {
			rows := (height - diam) / (side + gap)
			cols := (len(extra) + rows - 1) / rows
			n := min(cols, len(extra)-j/cols*cols)
			left = (c.w+gap-n*(side+gap))/2 + j%cols*(side+gap)
			top = y + diam + gap + j/cols*(side+gap)
		}
		c.remoteButton(image.Rect(left, top, left+side, top+side), infoKey{id: k.ID, icon: k.Icon})
	}
}

func (c *tessInfo) remoteRing(b image.Rectangle, pad [5]tessera.ControlKey) {
	d := b.Dx()
	pal := c.pal
	bg := lerp(pal.card, pal.sub, .12)
	c.roundFill(b, float64(d)/2, bg, bg)
	cx, cy := (b.Min.X+b.Max.X)/2, (b.Min.Y+b.Max.Y)/2
	// The labels use separate boxes. The active area of each arrow
	// extends across its whole sector, up to the diagonal separators.
	for _, dx := range []int{-1, 1} {
		for _, dy := range []int{-1, 1} {
			c.aaLine(float64(cx), float64(cy), float64(cx+dx*d*35/100), float64(cy+dy*d*35/100), float64(max(2, d/110)), pal.bg)
		}
	}
	ok := b.Inset(d / 3)
	c.roundFill(ok, float64(ok.Dy())/2, pal.bg, pal.bg)
	arrows := [4]image.Rectangle{
		image.Rect(ok.Min.X, b.Min.Y, ok.Max.X, ok.Min.Y),
		image.Rect(ok.Min.X, ok.Max.Y, ok.Max.X, b.Max.Y),
		image.Rect(b.Min.X, ok.Min.Y, ok.Min.X, ok.Max.Y),
		image.Rect(ok.Max.X, ok.Min.Y, b.Max.X, ok.Max.Y),
	}
	for i, at := range arrows {
		key := pad[i]
		if key.ID == "" {
			continue
		}
		ink := pal.text
		if c.press.on && remoteSector(b, at, c.press.at) {
			ink = tessLegible(pal.accent, bg, pal)
		}
		c.tessKeyIcon(key.Icon, at, min(106, d/5), ink)
		c.hit(at, key.ID)
		c.zones[len(c.zones)-1].tessTrack = b
	}
	if pad[4].ID != "" {
		inside := ok.Inset(max(2, d/110))
		fill := c.pressTinted(c.press.on && remoteSector(b, ok, c.press.at), pal.accent, pal.bg)
		c.roundFill(inside, float64(inside.Dy())/2, fill, fill)
		c.tessLine(inside, "OK", min(62, d/9), true, pal.bg)
		c.hit(ok, pad[4].ID)
		c.zones[len(c.zones)-1].tessTrack = b
	}
}
