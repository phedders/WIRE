package gui

import (
	"fmt"
	"os"

	"github.com/jezek/xgb"
	"github.com/jezek/xgb/xproto"

	"wire/internal/model"
)

// runX11 opens a native X11 window (also works under Xwayland) using pure Go
// X protocol bindings and software rendering.
func runX11(g *model.Graph, opts Options) error {
	conn, err := xgb.NewConn()
	if err != nil {
		return fmt.Errorf("connect to X11 display: %w", err)
	}
	defer conn.Close()
	setup := xproto.Setup(conn)
	if setup == nil {
		return fmt.Errorf("X11 setup failed")
	}
	screen := setup.DefaultScreen(conn)
	if screen == nil {
		return fmt.Errorf("X11 server has no default screen")
	}
	// Pick a 24-bit TrueColor visual.
	depth := screen.RootDepth
	visual := screen.RootVisual
	var bpp, scanPad byte
	for _, pf := range setup.PixmapFormats {
		if pf.Depth == depth {
			bpp, scanPad = pf.BitsPerPixel, pf.ScanlinePad
		}
	}
	for _, d := range screen.AllowedDepths {
		if d.Depth != 24 {
			continue
		}
		for _, v := range d.Visuals {
			if v.Class == xproto.VisualClassTrueColor && v.BitsPerRgbValue == 8 && v.RedMask == 0xff0000 && v.GreenMask == 0xff00 && v.BlueMask == 0xff {
				depth, visual = 24, v.VisualId
				for _, pf := range setup.PixmapFormats {
					if pf.Depth == 24 {
						bpp, scanPad = pf.BitsPerPixel, pf.ScanlinePad
					}
				}
				goto foundVisual
			}
		}
	}
foundVisual:
	if bpp != 32 {
		return fmt.Errorf("X11 visual unsupported: need a 32bpp TrueColor visual (got depth %d, %d bpp)", depth, bpp)
	}
	if scanPad == 0 {
		scanPad = 32
	}
	guiDebug("X11 screen %dx%d, depth %d, visual 0x%x, %d bpp, byte order %d", screen.WidthInPixels, screen.HeightInPixels, depth, visual, bpp, setup.ImageByteOrder)
	winW, winH := opts.Width, opts.Height
	if winW < 1120 {
		winW = 1120
	}
	if winH < 520 {
		winH = 520
	}
	if winW > int(screen.WidthInPixels) {
		winW = int(screen.WidthInPixels)
	}
	if winH > int(screen.HeightInPixels)-60 {
		winH = int(screen.HeightInPixels) - 60
	}
	if winH < 480 {
		winH = 480
	}
	win, err := xproto.NewWindowId(conn)
	if err != nil {
		return err
	}
	const eventMask = xproto.EventMaskExposure | xproto.EventMaskStructureNotify |
		xproto.EventMaskKeyPress | xproto.EventMaskKeyRelease |
		xproto.EventMaskButtonPress | xproto.EventMaskButtonRelease |
		xproto.EventMaskPointerMotion | xproto.EventMaskEnterWindow | xproto.EventMaskLeaveWindow
	err = xproto.CreateWindowChecked(conn, depth, win, screen.Root,
		0, 0, uint16(winW), uint16(winH), 0, xproto.WindowClassInputOutput, visual,
		xproto.CwBackPixel|xproto.CwBorderPixel|xproto.CwEventMask,
		[]uint32{0x000b1020, 0x000b1020, eventMask}).Check()
	if err != nil {
		return fmt.Errorf("create X11 window: %w", err)
	}
	// Window title, class and WM_DELETE_WINDOW protocol.
	atom := func(name string) xproto.Atom {
		r, e := xproto.InternAtom(conn, false, uint16(len(name)), name).Reply()
		if e != nil || r == nil {
			return 0
		}
		return r.Atom
	}
	wmProtocols := atom("WM_PROTOCOLS")
	wmDelete := atom("WM_DELETE_WINDOW")
	netWmName := atom("_NET_WM_NAME")
	utf8String := atom("UTF8_STRING")
	wmClass := atom("WM_CLASS")
	netWmPid := atom("_NET_WM_PID")
	titleAtom := atom("WM_NAME")
	if wmProtocols != 0 && wmDelete != 0 {
		data := make([]byte, 4)
		putU32(data, uint32(wmDelete))
		_ = xproto.ChangePropertyChecked(conn, xproto.PropModeReplace, win, wmProtocols, xproto.AtomAtom, 32, 1, data).Check()
	}
	title := "WIRE — Whole-system Inventory & Relationship Explorer"
	if netWmName != 0 && utf8String != 0 {
		_ = xproto.ChangePropertyChecked(conn, xproto.PropModeReplace, win, netWmName, utf8String, 8, uint32(len(title)), []byte(title)).Check()
	}
	if titleAtom != 0 {
		_ = xproto.ChangePropertyChecked(conn, xproto.PropModeReplace, win, titleAtom, xproto.AtomString, 8, uint32(len(title)), []byte(title)).Check()
	}
	if wmClass != 0 {
		_ = xproto.ChangePropertyChecked(conn, xproto.PropModeReplace, win, wmClass, xproto.AtomString, 8, uint32(len("wire\x00wire")), []byte("wire\x00wire")).Check()
	}
	if netWmPid != 0 {
		data := make([]byte, 4)
		putU32(data, uint32(pidOfProcess()))
		_ = xproto.ChangePropertyChecked(conn, xproto.PropModeReplace, win, netWmPid, xproto.AtomCardinal, 32, 1, data).Check()
	}
	// GC for PutImage.
	gc, err := xproto.NewGcontextId(conn)
	if err != nil {
		return err
	}
	if err := xproto.CreateGCChecked(conn, gc, xproto.Drawable(win), 0, nil).Check(); err != nil {
		return err
	}
	// Cursors (X cursor font); non-fatal if the font is unavailable.
	var curDefault, curPointer, curText uint32
	if font, err := xproto.NewFontId(conn); err == nil {
		if xproto.OpenFontChecked(conn, font, uint16(len("cursor")), "cursor").Check() == nil {
			mk := func(glyph uint16) uint32 {
				cid, e := xproto.NewCursorId(conn)
				if e != nil {
					return 0
				}
				if xproto.CreateGlyphCursorChecked(conn, cid, font, font, glyph, glyph, 0, 0, 0, 65535, 65535, 65535).Check() != nil {
					return 0
				}
				return uint32(cid)
			}
			curDefault = mk(68) // XC_left_ptr
			curPointer = mk(60) // XC_hand2
			curText = mk(152)   // XC_xterm
		}
	}
	var appliedCursor uint32
	setCursor := func(want uint32) {
		if want == 0 || want == appliedCursor {
			return
		}
		appliedCursor = want
		_ = xproto.ChangeWindowAttributesChecked(conn, win, xproto.CwCursor, []uint32{want}).Check()
	}
	_ = xproto.MapWindowChecked(conn, win).Check()
	conn.Sync()

	ui, err := NewUI(g, opts)
	if err != nil {
		return err
	}
	ui.Resize(winW, winH, 1)
	ui.RebuildForBackend()

	// Keyboard mapping.
	perKey := 1
	var keysyms []xproto.Keysym
	minKC := setup.MinKeycode
	if r, err := xproto.GetKeyboardMapping(conn, minKC, byte(setup.MaxKeycode-setup.MinKeycode+1)).Reply(); err == nil && r != nil {
		perKey = int(r.KeysymsPerKeycode)
		keysyms = r.Keysyms
	}
	lookupKey := func(kc xproto.Keycode, state uint16, ksymOut *xproto.Keysym) string {
		idx := int(kc) - int(minKC)
		if perKey <= 0 || idx < 0 || (idx+1)*perKey > len(keysyms) {
			return ""
		}
		syms := keysyms[idx*perKey : (idx+1)*perKey]
		ks := syms[0]
		if state&xproto.ModMaskShift != 0 && len(syms) > 1 && syms[1] != 0 {
			ks = syms[1]
		}
		if ksymOut != nil {
			*ksymOut = ks
		}
		ctrl := state&xproto.ModMaskControl != 0
		if ctrl {
			if ks >= 'a' && ks <= 'z' {
				return "ctrl+" + string(rune(ks))
			}
			if ks >= 'A' && ks <= 'Z' {
				return "ctrl+" + string(rune(ks+32))
			}
			return "ctrl+" + fmt.Sprint(ks)
		}
		switch ks {
		case 0xff0d, 0xff8d:
			return "return"
		case 0xff1b:
			return "escape"
		case 0xff08:
			return "backspace"
		case 0xff09:
			return "tab"
		case 0xff51:
			return "left"
		case 0xff52:
			return "up"
		case 0xff53:
			return "right"
		case 0xff54:
			return "down"
		case 0xff55:
			return "pgup"
		case 0xff56:
			return "pgdown"
		case 0xff50:
			return "home"
		case 0xff57:
			return "end"
		case 0x2b, 0xffab:
			return "plus"
		case 0x2d, 0xffad:
			return "minus"
		case 0x2f, 0xffaf:
			return "/"
		case 0x3d:
			return "="
		case 0x3f:
			return "?"
		case 0x30, 0xffb0:
			return "0"
		}
		if ks >= 0x20 && ks <= 0x7e {
			r := rune(ks)
			if r >= 'A' && r <= 'Z' {
				r += 32
			}
			return string(r)
		}
		return ""
	}

	winWidth, winHeight := winW, winH
	dirty := true
	wantCursor := uint32(0)
	var titleSet bool
	_ = titleSet
	present := func() {
		if winWidth <= 0 || winHeight <= 0 || ui.Closed() {
			return
		}
		img := ui.Render()
		if img == nil {
			return
		}
		if img.Bounds().Dx() != winWidth || img.Bounds().Dy() != winHeight {
			guiDebug("Render size mismatch: img %v, window %dx%d", img.Bounds(), winWidth, winHeight)
			return
		}
		buf := make([]byte, winWidth*winHeight*4)
		src := img.Pix
		lsb := setup.ImageByteOrder == 0 // LSBFirst
		for i, j := 0, 0; i+3 < len(src); i, j = i+4, j+4 {
			if lsb {
				buf[j+0] = src[i+2]
				buf[j+1] = src[i+1]
				buf[j+2] = src[i+0]
				buf[j+3] = 0xff
			} else {
				buf[j+0] = 0xff
				buf[j+1] = src[i+0]
				buf[j+2] = src[i+1]
				buf[j+3] = src[i+2]
			}
		}
		// xgb does not enable BIG-REQUESTS, so PutImage requests must stay
		// below the server's core maximum request size. Draw horizontal strips.
		maxReq := int(setup.MaximumRequestLength) * 4
		if maxReq <= 4096 {
			maxReq = 262140
		}
		rowBytes := winWidth * 4
		stripH := (maxReq - 64) / rowBytes
		if stripH < 1 {
			stripH = 1
		}
		if stripH > winHeight {
			stripH = winHeight
		}
		for sy := 0; sy < winHeight; sy += stripH {
			sh := stripH
			if sy+sh > winHeight {
				sh = winHeight - sy
			}
			strip := buf[sy*rowBytes : (sy+sh)*rowBytes]
			perr := xproto.PutImageChecked(conn, xproto.ImageFormatZPixmap, xproto.Drawable(win), gc,
				uint16(winWidth), uint16(sh), 0, int16(sy), 0, depth, strip).Check()
			if perr != nil {
				guiDebug("PutImage strip %d error: %v", sy, perr)
				break
			}
		}
		// Cursor follows hover / search focus.
		if ui.searchFocused && curText != 0 {
			wantCursor = curText
		} else if ui.hoverKey != "" && curPointer != 0 {
			wantCursor = curPointer
		} else {
			wantCursor = curDefault
		}
		setCursor(wantCursor)
	}
	handle := func(ev xgb.Event) {
		switch e := ev.(type) {
		case xproto.ExposeEvent:
			if e.Count == 0 {
				dirty = true
			}
		case xproto.ConfigureNotifyEvent:
			guiDebug("ConfigureNotify %dx%d (was %dx%d)", e.Width, e.Height, winWidth, winHeight)
			if int(e.Width) != winWidth || int(e.Height) != winHeight {
				winWidth, winHeight = int(e.Width), int(e.Height)
				ui.Resize(winWidth, winHeight, 1)
				dirty = true
			}
		case xproto.KeyPressEvent:
			var ks xproto.Keysym
			key := lookupKey(e.Detail, e.State, &ks)
			if key == "" {
				return
			}
			runes := ""
			if ks >= 0x20 && ks <= 0x7e {
				runes = string(rune(ks))
			} else if ks >= 0xa0 && ks <= 0xff {
				runes = string(rune(ks))
			}
			ui.HandleEvent(Event{Type: EvKey, Key: key, Runes: runes})
			dirty = true
		case xproto.ButtonPressEvent:
			x, y := float64(e.EventX), float64(e.EventY)
			switch e.Detail {
			case 1:
				ui.HandleEvent(Event{Type: EvDown, X: x, Y: y, Shift: e.State&xproto.ModMaskShift != 0})
				dirty = true
			case 3:
				ui.HandleEvent(Event{Type: EvDown, X: x, Y: y, Right: true, Shift: e.State&xproto.ModMaskShift != 0})
				dirty = true
			case 4:
				ui.HandleEvent(Event{Type: EvWheel, X: x, Y: y, Delta: 1, Shift: e.State&xproto.ModMaskShift != 0, Ctrl: e.State&xproto.ModMaskControl != 0})
				dirty = true
			case 5:
				ui.HandleEvent(Event{Type: EvWheel, X: x, Y: y, Delta: -1, Shift: e.State&xproto.ModMaskShift != 0, Ctrl: e.State&xproto.ModMaskControl != 0})
				dirty = true
			}
		case xproto.ButtonReleaseEvent:
			if e.Detail == 1 {
				ui.HandleEvent(Event{Type: EvUp, X: float64(e.EventX), Y: float64(e.EventY)})
				dirty = true
			}
		case xproto.MotionNotifyEvent:
			ui.HandleEvent(Event{Type: EvMotion, X: float64(e.EventX), Y: float64(e.EventY), Shift: e.State&xproto.ModMaskShift != 0})
			dirty = true
		case xproto.EnterNotifyEvent:
			ui.HandleEvent(Event{Type: EvEnter, X: float64(e.EventX), Y: float64(e.EventY)})
			dirty = true
		case xproto.LeaveNotifyEvent:
			ui.HandleEvent(Event{Type: EvLeave})
			dirty = true
		case xproto.ClientMessageEvent:
			if e.Type == wmProtocols && len(e.Data.Data32) > 0 && xproto.Atom(e.Data.Data32[0]) == wmDelete {
				ui.Close()
			}
		}
	}
	// Give the server a moment to send the first ConfigureNotify with the real
	// size; the initial frame is drawn with the requested size.
	for !ui.Closed() {
		ev, err := conn.WaitForEvent()
		if err != nil {
			if _, ok := err.(xgb.Error); ok {
				guiDebug("X11 event error: %v", err)
				continue
			}
			return err
		}
		if ev != nil {
			handle(ev)
		}
		for {
			e2, err2 := conn.PollForEvent()
			if err2 != nil {
				if _, ok := err2.(xgb.Error); ok {
					continue
				}
				return err2
			}
			if e2 == nil {
				break
			}
			handle(e2)
		}
		if dirty && !ui.Closed() {
			present()
			dirty = false
		}
	}
	return nil
}

func putU32(b []byte, v uint32) {
	b[0] = byte(v)
	b[1] = byte(v >> 8)
	b[2] = byte(v >> 16)
	b[3] = byte(v >> 24)
}

func pidOfProcess() int { return os.Getpid() }
