package tessera

import (
	"strings"
	"unicode/utf8"

	"github.com/HuskerMinion/techo5/echod/internal/lib/locale"
)

// The same QWERTY letter groups are available on each screen. Prefer the
// screen language's letters first. Keep entries to one precomposed rune so
// cursor movement, deletion and Home Assistant character limits agree.
func accentLetters(key, lang string) string {
	if utf8.RuneCountInString(key) != 1 {
		return ""
	}
	base := strings.ToLower(key)
	letters := map[string]string{
		"a": "áàâäãåæ", "e": "éèêëę", "i": "íìîï", "o": "óòôöõø", "u": "úùûü",
		"c": "çćč", "n": "ñń", "s": "ßśš", "y": "ýÿ", "z": "žźż", "l": "ł",
	}[base]
	preferred := ""
	switch lang {
	case "ca", "ca-valencia":
		preferred = "àçéèíïòóúü"
	case "de":
		preferred = "äöüß"
	case "es", "gl":
		preferred = "áéíñóúü"
	case "fr":
		preferred = "àâæçéèêëîïôœùûüÿ"
		if base == "o" {
			letters += "œ"
		}
	case "it":
		preferred = "àèéìòù"
	case "nl":
		preferred = "ëïé"
	case "pl":
		preferred = "ąćęłńóśźż"
		if base == "a" {
			letters += "ą"
		}
	case "ro":
		preferred = "ăâîșț"
		letters += map[string]string{"a": "ă", "s": "ș", "t": "ț"}[base]
	case "tr":
		preferred = "çğıöşü"
		letters += map[string]string{"g": "ğ", "i": "ı", "s": "ş"}[base]
	}
	var variants strings.Builder
	for _, r := range preferred {
		if strings.ContainsRune(letters, r) {
			variants.WriteRune(r)
			letters = strings.ReplaceAll(letters, string(r), "")
		}
	}
	variants.WriteString(letters)
	if key == base {
		return variants.String()
	}
	// A capital sharp S is absent from the stock shifted strip.
	return locale.Upper(lang, strings.ReplaceAll(variants.String(), "ß", ""))
}

// HoldLetter captures only an opaque stamp. No draft or typed text is
// retained by the gesture. A different key, new draft or new session
// invalidates its release. The callback can only insert one offered letter.
func HoldLetter(i int, entity, rev, key, lang string) (string, func(rune)) {
	s := current.Load()
	ch, ok := strings.CutPrefix(key, "edit:key:")
	if s == nil || !ok {
		return "", nil
	}
	letters := accentLetters(ch, lang)
	if letters == "" {
		return "", nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	p := s.panel
	if p == nil || p.index != i || p.entity != entity || p.rev != rev || p.draft == nil || p.draft.Symbols || p.draft.Shifted != (ch != strings.ToLower(ch)) {
		return "", nil
	}
	stamp := new(byte)
	p.draft.hold = stamp
	return letters, func(r rune) {
		if strings.ContainsRune(letters, r) {
			edit(i, entity, rev, "edit:key:"+string(r), editSource{hold: stamp})
		}
	}
}
