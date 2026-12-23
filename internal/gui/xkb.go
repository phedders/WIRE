package gui

import (
	"strconv"
	"strings"
)

// xkbKeymap is a small, purpose-built parser for the resolved XKB keymap text
// that compositors send through wl_keyboard.keymap. It only extracts what a
// text/navigation UI needs: evdev keycode -> keysym levels for group 1.
//
// Parsing the keymap (instead of assuming a US evdev layout) makes keyboard
// shortcuts and text input work with non-US layouts and with virtual keyboards
// such as wtype, which install their own temporary keymaps.
type xkbKeymap struct {
	keys map[uint32][]uint32 // evdev keycode -> keysyms [base, shift, altgr, shift+altgr]
}

// Signals an empty/unusable keymap.
func (k *xkbKeymap) valid() bool { return k != nil && len(k.keys) > 0 }

func parseXKBKeymap(text string) *xkbKeymap {
	text = stripXKBComments(text)
	km := &xkbKeymap{keys: map[uint32][]uint32{}}
	keycodes := map[string]uint32{}
	// 1. Keycodes sections: <NAME> = number;
	for _, body := range xkbSections(text, "xkb_keycodes") {
		for i := 0; i < len(body); i++ {
			if body[i] != '<' {
				continue
			}
			j := strings.IndexByte(body[i+1:], '>')
			if j < 0 {
				break
			}
			name := strings.TrimSpace(body[i+1 : i+1+j])
			rest := body[i+1+j+1:]
			k := strings.IndexByte(rest, ';')
			if k < 0 {
				break
			}
			stmt := strings.TrimSpace(rest[:k])
			if strings.HasPrefix(stmt, "=") {
				val := strings.TrimSpace(strings.TrimPrefix(stmt, "="))
				if n, err := strconv.ParseUint(val, 10, 32); err == nil {
					keycodes[name] = uint32(n)
				}
			}
			i = i + 1 + j + 1 + k
		}
	}
	// 2. Symbols sections: key <NAME> { [ sym, sym, ... ] };
	defs := map[string][]uint32{}
	for _, body := range xkbSections(text, "xkb_symbols") {
		i := 0
		for i < len(body) {
			idx := strings.Index(body[i:], "key")
			if idx < 0 {
				break
			}
			pos := i + idx
			// "key" must be a standalone keyword (not key.type etc.).
			if pos > 0 && isIdentByte(body[pos-1]) {
				i = pos + 3
				continue
			}
			after := pos + 3
			if after < len(body) && body[after] == '.' {
				// key.type[...] = "..."; skip
				i = after
				continue
			}
			for after < len(body) && (body[after] == ' ' || body[after] == '\t' || body[after] == '\n' || body[after] == '\r') {
				after++
			}
			// Optional override/replace/augment keywords appear before "key", so
			// seeing "key <" is enough here.
			if after >= len(body) || body[after] != '<' {
				i = pos + 3
				continue
			}
			closeName := strings.IndexByte(body[after+1:], '>')
			if closeName < 0 {
				break
			}
			name := strings.TrimSpace(body[after+1 : after+1+closeName])
			p := after + 1 + closeName + 1
			for p < len(body) && body[p] != '{' {
				p++
			}
			if p >= len(body) {
				break
			}
			// Find the matching closing brace (actions may contain nested braces).
			depth := 0
			q := p
			inStr := false
			for ; q < len(body); q++ {
				ch := body[q]
				if ch == '"' {
					inStr = !inStr
					continue
				}
				if inStr {
					continue
				}
				if ch == '{' {
					depth++
				} else if ch == '}' {
					depth--
					if depth == 0 {
						break
					}
				}
			}
			if q >= len(body) {
				break
			}
			block := body[p+1 : q]
			if syms := parseXKBSymbolsBlock(block); len(syms) > 0 {
				defs[name] = syms
			}
			i = q + 1
		}
	}
	// 3. Convert key names to evdev keycodes.
	for name, syms := range defs {
		kc, ok := keycodes[name]
		if !ok {
			// Some generated keymaps use names like "I123" directly as keycodes.
			if strings.HasPrefix(name, "I") {
				if n, err := strconv.ParseUint(name[1:], 10, 32); err == nil {
					kc = uint32(n)
					ok = true
				}
			}
		}
		if !ok || kc < 8 {
			continue
		}
		km.keys[kc-8] = syms
	}
	return km
}

func isIdentByte(c byte) bool {
	return c == '_' || (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9')
}

// stripXKBComments removes // and /* */ comments without touching quoted text.
func stripXKBComments(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	inStr := false
	for i := 0; i < len(s); {
		c := s[i]
		if inStr {
			b.WriteByte(c)
			if c == '\\' && i+1 < len(s) {
				b.WriteByte(s[i+1])
				i += 2
				continue
			}
			if c == '"' {
				inStr = false
			}
			i++
			continue
		}
		if c == '"' {
			inStr = true
			b.WriteByte(c)
			i++
			continue
		}
		if c == '/' && i+1 < len(s) && s[i+1] == '/' {
			for i < len(s) && s[i] != '\n' {
				i++
			}
			continue
		}
		if c == '/' && i+1 < len(s) && s[i+1] == '*' {
			i += 2
			for i+1 < len(s) && !(s[i] == '*' && s[i+1] == '/') {
				i++
			}
			i += 2
			continue
		}
		b.WriteByte(c)
		i++
	}
	return b.String()
}

// xkbSections returns the brace bodies of all sections with the given keyword.
func xkbSections(text, keyword string) []string {
	var out []string
	for search := 0; ; {
		idx := strings.Index(text[search:], keyword)
		if idx < 0 {
			break
		}
		pos := search + idx
		// Keyword must be a standalone word.
		if pos > 0 && isIdentByte(text[pos-1]) {
			search = pos + len(keyword)
			continue
		}
		after := pos + len(keyword)
		// Next character must not be an identifier character.
		if after < len(text) && isIdentByte(text[after]) {
			search = after
			continue
		}
		// Skip the optional quoted name and find '{'.
		p := after
		for p < len(text) && text[p] != '{' && text[p] != ';' {
			p++
		}
		if p >= len(text) || text[p] != '{' {
			search = after
			continue
		}
		depth := 0
		q := p
		inStr := false
		for ; q < len(text); q++ {
			ch := text[q]
			if ch == '"' {
				inStr = !inStr
				continue
			}
			if inStr {
				continue
			}
			if ch == '{' {
				depth++
			} else if ch == '}' {
				depth--
				if depth == 0 {
					break
				}
			}
		}
		if q >= len(text) {
			break
		}
		out = append(out, text[p+1:q])
		search = q + 1
	}
	return out
}

// parseXKBSymbolsBlock extracts up to four keysyms from a key definition body.
// It accepts both "key <X> { [ a, A ] };" and the explicit form
// 'key <X> { type[Group1]="TWO_LEVEL", symbols[Group1]= [ a, A ] };'.
func parseXKBSymbolsBlock(block string) []uint32 {
	// Find the first top-level '[' and its matching ']'.
	start := -1
	depth := 0
	for i := 0; i < len(block); i++ {
		switch block[i] {
		case '{':
			depth++
		case '}':
			if depth > 0 {
				depth--
			}
		case '[':
			if depth == 0 {
				start = i
			}
		}
		if start >= 0 {
			break
		}
	}
	if start < 0 {
		return nil
	}
	end := -1
	depth = 0
	for i := start; i < len(block); i++ {
		switch block[i] {
		case '[':
			depth++
		case ']':
			depth--
			if depth == 0 {
				end = i
			}
		}
		if end >= 0 {
			break
		}
	}
	if end < 0 {
		return nil
	}
	inner := block[start+1 : end]
	toks := splitTopLevel(inner, ',')
	var syms []uint32
	for _, tok := range toks {
		if len(syms) >= 4 {
			break
		}
		name := strings.TrimSpace(tok)
		name = strings.TrimPrefix(name, "=")
		name = strings.TrimSpace(name)
		// Strip actions or trailing annotations.
		if i := strings.IndexAny(name, "{("); i >= 0 {
			name = strings.TrimSpace(name[:i])
		}
		if name == "" || name == "NoSymbol" || name == "VoidSymbol" || name == "None" {
			syms = append(syms, 0)
			continue
		}
		syms = append(syms, keysymFromName(name))
	}
	// Trim trailing zeros only if at least one nonzero remains.
	for len(syms) > 1 && syms[len(syms)-1] == 0 {
		syms = syms[:len(syms)-1]
	}
	return syms
}

func splitTopLevel(s string, sep byte) []string {
	var out []string
	depth := 0
	start := 0
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '[', '{', '(':
			depth++
		case ']', '}', ')':
			if depth > 0 {
				depth--
			}
		case sep:
			if depth == 0 {
				out = append(out, s[start:i])
				start = i + 1
			}
		}
	}
	out = append(out, s[start:])
	return out
}

// keysymToKey converts an X11 keysym to our UI key name and printable rune.
// shift/altgr have already been applied when choosing the keysym level; caps
// only affects letters here.
func keysymToKey(ks uint32, ctrl, caps bool) (string, string) {
	if ks == 0 {
		return "", ""
	}
	// Control combinations for letters (a-z / A-Z).
	if ctrl {
		if ks >= 'a' && ks <= 'z' {
			return "ctrl+" + string(rune(ks)), ""
		}
		if ks >= 'A' && ks <= 'Z' {
			return "ctrl+" + string(rune(ks+32)), ""
		}
		switch ks {
		case 0x2f: // slash
			return "ctrl+/", ""
		}
		return "", ""
	}
	// Special keys.
	switch ks {
	case 0xff1b:
		return "escape", ""
	case 0xff08, 0xffff:
		return "backspace", ""
	case 0xff09:
		return "tab", ""
	case 0xff0d, 0xff8d:
		return "return", ""
	case 0xff50:
		return "home", ""
	case 0xff51:
		return "left", ""
	case 0xff52:
		return "up", ""
	case 0xff53:
		return "right", ""
	case 0xff54:
		return "down", ""
	case 0xff55:
		return "pgup", ""
	case 0xff56:
		return "pgdown", ""
	case 0xff57:
		return "end", ""
	case 0xffab:
		return "plus", "+"
	case 0xffad:
		return "minus", "-"
	case 0xffaf:
		return "/", "/"
	case 0xff80: // KP_Space
		return "space", " "
	}
	if ks >= 0xffb0 && ks <= 0xffb9 { // KP_0..KP_9
		d := byte('0' + (ks - 0xffb0))
		return string(d), string(d)
	}
	// Unicode keysyms 0x01000000..0x0110ffff.
	if ks >= 0x01000000 && ks <= 0x0110ffff {
		r := rune(ks & 0xffffff)
		return runeToKey(r, ctrl, caps, false)
	}
	if ks >= 0x20 && ks <= 0x7e {
		return runeToKey(rune(ks), ctrl, caps, true)
	}
	if ks >= 0xa0 && ks <= 0xff {
		return runeToKey(rune(ks), ctrl, caps, true)
	}
	return "", ""
}

func runeToKey(r rune, ctrl, caps, asciiKeysym bool) (string, string) {
	if ctrl {
		if r >= 'a' && r <= 'z' {
			return "ctrl+" + string(r), ""
		}
		if r >= 'A' && r <= 'Z' {
			return "ctrl+" + string(r+32), ""
		}
		return "", ""
	}
	if r >= 'a' && r <= 'z' {
		out := r
		if caps {
			out -= 32
		}
		return string(r), string(out)
	}
	if r >= 'A' && r <= 'Z' {
		out := r
		if caps {
			out += 32
		}
		return string(r + 32), string(out)
	}
	switch r {
	case '+':
		return "plus", "+"
	case '-':
		return "minus", "-"
	case '/':
		return "/", "/"
	case '?':
		return "?", "?"
	case '=':
		return "=", "="
	case ' ':
		return "space", " "
	}
	return string(r), string(r)
}

// keysymFromName resolves common symbolic keysym names. Numeric keysyms are
// accepted as decimal or 0x-prefixed hex.
func keysymFromName(name string) uint32 {
	if name == "" {
		return 0
	}
	if n, err := strconv.ParseUint(name, 0, 32); err == nil {
		return uint32(n)
	}
	if strings.HasPrefix(name, "U") && len(name) >= 5 {
		if n, err := strconv.ParseUint(name[1:], 16, 32); err == nil {
			return 0x01000000 | uint32(n)
		}
	}
	if len(name) == 1 {
		c := name[0]
		if c >= 0x20 && c <= 0x7e {
			return uint32(c)
		}
	}
	if v, ok := namedKeysyms[name]; ok {
		return v
	}
	// Latin-1 names that xkbcommon emits for non-ASCII characters (e.g. "eacute").
	if v, ok := latin1Keysyms[name]; ok {
		return v
	}
	return 0
}

var namedKeysyms = map[string]uint32{
	"space": 0x20, "exclam": 0x21, "quotedbl": 0x22, "numbersign": 0x23,
	"dollar": 0x24, "percent": 0x25, "ampersand": 0x26, "apostrophe": 0x27,
	"quoteright": 0x27, "parenleft": 0x28, "parenright": 0x29, "asterisk": 0x2a,
	"plus": 0x2b, "comma": 0x2c, "minus": 0x2d, "period": 0x2e, "slash": 0x2f,
	"colon": 0x3a, "semicolon": 0x3b, "less": 0x3c, "equal": 0x3d, "greater": 0x3e,
	"question": 0x3f, "at": 0x40, "bracketleft": 0x5b, "backslash": 0x5c,
	"bracketright": 0x5d, "asciicircum": 0x5e, "underscore": 0x5f, "grave": 0x60,
	"quoteleft": 0x60, "braceleft": 0x7b, "bar": 0x7c, "braceright": 0x7d,
	"asciitilde": 0x7e,
	"Escape":     0xff1b, "BackSpace": 0xff08, "Tab": 0xff09, "ISO_Left_Tab": 0xff09,
	"Return": 0xff0d, "KP_Enter": 0xff8d, "Home": 0xff50, "Left": 0xff51,
	"Up": 0xff52, "Right": 0xff53, "Down": 0xff54, "Prior": 0xff55,
	"Page_Up": 0xff55, "Next": 0xff56, "Page_Down": 0xff56, "End": 0xff57,
	"KP_Add": 0xffab, "KP_Subtract": 0xffad, "KP_Divide": 0xffaf,
	"KP_Multiply": 0xffaa, "KP_Decimal": 0xffae, "KP_Space": 0xff80,
	"KP_0": 0xffb0, "KP_1": 0xffb1, "KP_2": 0xffb2, "KP_3": 0xffb3,
	"KP_4": 0xffb4, "KP_5": 0xffb5, "KP_6": 0xffb6, "KP_7": 0xffb7,
	"KP_8": 0xffb8, "KP_9": 0xffb9,
	"Delete": 0xffff, "Insert": 0xff63,
}

var latin1Keysyms = map[string]uint32{
	"nobreakspace": 0xa0, "exclamdown": 0xa1, "cent": 0xa2, "sterling": 0xa3,
	"currency": 0xa4, "yen": 0xa5, "brokenbar": 0xa6, "section": 0xa7,
	"diaeresis": 0xa8, "copyright": 0xa9, "ordfeminine": 0xaa, "guillemotleft": 0xab,
	"notsign": 0xac, "hyphen": 0xad, "registered": 0xae, "macron": 0xaf,
	"degree": 0xb0, "plusminus": 0xb1, "twosuperior": 0xb2, "threesuperior": 0xb3,
	"acute": 0xb4, "mu": 0xb5, "paragraph": 0xb6, "periodcentered": 0xb7,
	"cedilla": 0xb8, "onesuperior": 0xb9, "masculine": 0xba, "guillemotright": 0xbb,
	"onequarter": 0xbc, "onehalf": 0xbd, "threequarters": 0xbe, "questiondown": 0xbf,
	"Agrave": 0xc0, "Aacute": 0xc1, "Acircumflex": 0xc2, "Atilde": 0xc3,
	"Adiaeresis": 0xc4, "Aring": 0xc5, "AE": 0xc6, "Ccedilla": 0xc7,
	"Egrave": 0xc8, "Eacute": 0xc9, "Ecircumflex": 0xca, "Ediaeresis": 0xcb,
	"Igrave": 0xcc, "Iacute": 0xcd, "Icircumflex": 0xce, "Idiaeresis": 0xcf,
	"ETH": 0xd0, "Ntilde": 0xd1, "Ograve": 0xd2, "Oacute": 0xd3,
	"Ocircumflex": 0xd4, "Otilde": 0xd5, "Odiaeresis": 0xd6, "multiply": 0xd7,
	"Oslash": 0xd8, "Ugrave": 0xd9, "Uacute": 0xda, "Ucircumflex": 0xdb,
	"Udiaeresis": 0xdc, "Yacute": 0xdd, "THORN": 0xde, "ssharp": 0xdf,
	"agrave": 0xe0, "aacute": 0xe1, "acircumflex": 0xe2, "atilde": 0xe3,
	"adiaeresis": 0xe4, "aring": 0xe5, "ae": 0xe6, "ccedilla": 0xe7,
	"egrave": 0xe8, "eacute": 0xe9, "ecircumflex": 0xea, "ediaeresis": 0xeb,
	"igrave": 0xec, "iacute": 0xed, "icircumflex": 0xee, "idiaeresis": 0xef,
	"eth": 0xf0, "ntilde": 0xf1, "ograve": 0xf2, "oacute": 0xf3,
	"ocircumflex": 0xf4, "otilde": 0xf5, "odiaeresis": 0xf6, "division": 0xf7,
	"oslash": 0xf8, "ugrave": 0xf9, "uacute": 0xfa, "ucircumflex": 0xfb,
	"udiaeresis": 0xfc, "yacute": 0xfd, "thorn": 0xfe, "ydiaeresis": 0xff,
}

// translateKey uses the current XKB keymap when available and falls back to
// the built-in US evdev map otherwise.
func (w *wlConn) translateKey(code uint32) (string, string) {
	if w.xkb.valid() {
		syms, ok := w.xkb.keys[code]
		if ok && len(syms) > 0 {
			level := 0
			if w.altGr {
				level = 2
				if w.shiftDown && len(syms) > 3 {
					level = 3
				}
			} else if w.shiftDown && len(syms) > 1 {
				level = 1
			}
			if level < len(syms) && syms[level] != 0 {
				return keysymToKey(syms[level], w.ctrlDown, w.capsLock)
			}
			// Some levels are undefined (NoSymbol): fall back to base.
			if syms[0] != 0 {
				return keysymToKey(syms[0], w.ctrlDown, w.capsLock)
			}
		}
		// A valid keymap that has no entry for this keycode: return nothing
		// rather than guessing with a different layout.
		return "", ""
	}
	return waylandKey(code, w.shiftDown, w.ctrlDown, w.capsLock)
}
