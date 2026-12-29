package tessera

// Contact is the comparable identity of a layout, connection and focused
// panel. It retains no layout, user input or operation and grants no access.
type Contact struct {
	layout, panel *byte
	mode          string
	page          int
	peer, session uint64
}

// CaptureContact records the owner of a frame or a gesture. Ordinary tile
// state updates keep the same identity. No receiver lock or view is needed.
func CaptureContact() (c Contact) {
	s := current.Load()
	if s == nil {
		return c
	}
	c.layout = s.recv.touchLayout.Load()
	c.session = s.recv.touchSession.Load()
	c.peer = peerChanges.Load()
	s.mu.Lock()
	if p := s.panel; p != nil {
		if p.opening == nil {
			p.opening = new(byte)
		}
		c.panel, c.mode, c.page = p.opening, p.mode, p.page
	}
	s.mu.Unlock()
	return c
}
