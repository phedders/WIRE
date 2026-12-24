package gui

import (
	"encoding/binary"
	"errors"
	"fmt"
	"image"
	"math"
	"os"
	"strconv"
	"strings"
	"time"

	"golang.org/x/sys/unix"

	"wire/internal/model"
)

// This file implements a small, dependency-free Wayland client for the core
// protocol, xdg-shell and cursor-shape-v1. It only uses software rendering via
// wl_shm, which keeps WIRE a single static binary.

const (
	wlDisplayID = 1

	wlShmFormatXRGB8888 = 0
	wlShmFormatARGB8888 = 1
)

type wlMsg struct {
	b []byte
}

func newWLMsg(objID, opcode uint32) *wlMsg {
	m := &wlMsg{b: make([]byte, 8, 64)}
	// Wayland wire header: object id, then (size << 16 | opcode).
	binary.NativeEndian.PutUint32(m.b[0:4], objID)
	binary.NativeEndian.PutUint32(m.b[4:8], opcode)
	return m
}

func (m *wlMsg) uint(v uint32) *wlMsg {
	var x [4]byte
	binary.NativeEndian.PutUint32(x[:], v)
	m.b = append(m.b, x[:]...)
	return m
}

func (m *wlMsg) int(v int32) *wlMsg { return m.uint(uint32(v)) }

func (m *wlMsg) fixed(v float64) *wlMsg { return m.int(int32(math.Round(v * 256))) }

func (m *wlMsg) newID(id uint32) *wlMsg { return m.uint(id) }

func (m *wlMsg) str(s string) *wlMsg {
	// String: uint32 length including NUL, bytes, NUL, padded to 4.
	n := len(s) + 1
	m.uint(uint32(n))
	m.b = append(m.b, s...)
	m.b = append(m.b, 0)
	for len(m.b)%4 != 0 {
		m.b = append(m.b, 0)
	}
	return m
}

func (m *wlMsg) array(b []byte) *wlMsg {
	m.uint(uint32(len(b)))
	m.b = append(m.b, b...)
	for len(m.b)%4 != 0 {
		m.b = append(m.b, 0)
	}
	return m
}

func (m *wlMsg) finish() []byte {
	// size includes the 8-byte header; opcode is in the low 16 bits.
	word := (uint32(len(m.b)) << 16) | (binary.NativeEndian.Uint32(m.b[4:8]) & 0xffff)
	binary.NativeEndian.PutUint32(m.b[4:8], word)
	return m.b
}

type wlCallback struct {
	id uint32
	fn func()
}

type wlBuffer struct {
	id     uint32
	data   []byte
	w, h   int
	busy   bool
	stale  bool
	shmBuf bool
}

type wlOutput struct {
	id    uint32
	name  string
	scale int
}

type wlConn struct {
	fd        int
	inbuf     []byte
	fds       []int
	nextID    uint32
	callbacks map[uint32]func()
	fatal     error
	closed    bool
	redraw    bool

	// globals from wl_registry
	globals map[uint32]struct {
		name    string
		version uint32
	}

	registryID   uint32
	compositorID uint32
	compositorV  uint32
	shmID        uint32
	wmBaseID     uint32
	seatID       uint32
	cursorMgrID  uint32
	outputs      map[uint32]*wlOutput
	outputScales []int

	surfaceID   uint32
	xdgSurfID   uint32
	toplevelID  uint32
	pointerID   uint32
	keyboardID  uint32
	cursorDevID uint32

	// pointer state
	pointerFocused  bool
	ptrX, ptrY      float64
	ptrSerial       uint32
	lastCursorShape uint32
	cursorSurfaceID uint32
	cursorBufID     uint32
	fallbackCursor  bool

	// keyboard state
	keyboardFocused bool
	shiftDown       bool
	ctrlDown        bool
	capsLock        bool
	altGr           bool
	xkb             *xkbKeymap

	// xdg configure state
	configured bool
	pendingW   int
	pendingH   int
	winW, winH int
	scale      int

	ui      *UI
	shmPool []*wlBuffer
}

func allocID(w *wlConn) uint32 {
	id := w.nextID
	w.nextID++
	return id
}

func (w *wlConn) send(m *wlMsg, fds ...int) error {
	buf := m.finish()
	var oob []byte
	if len(fds) > 0 {
		oob = unix.UnixRights(fds...)
	}
	for {
		n, err := unix.SendmsgN(w.fd, buf, oob, nil, 0)
		if err == unix.EINTR {
			continue
		}
		if err != nil {
			return err
		}
		if n >= len(buf) {
			return nil
		}
		buf = buf[n:]
		oob = nil
	}
}

func (w *wlConn) roundtrip(timeout time.Duration) error {
	if w.fatal != nil {
		return w.fatal
	}
	cbID := allocID(w)
	done := false
	w.callbacks[cbID] = func() { done = true }
	if err := w.send(newWLMsg(wlDisplayID, 0).newID(cbID)); err != nil {
		return err
	}
	deadline := time.Now().Add(timeout)
	for !done {
		if w.fatal != nil {
			return w.fatal
		}
		remain := time.Until(deadline)
		if remain <= 0 {
			return fmt.Errorf("wayland roundtrip timed out")
		}
		ms := int(remain / time.Millisecond)
		if ms > 250 {
			ms = 250
		}
		ready, err := w.pollRead(ms)
		if err != nil {
			return err
		}
		if w.fatal != nil {
			return w.fatal
		}
		if !ready {
			continue
		}
		if err := w.readAvailable(); err != nil {
			return err
		}
	}
	return w.fatal
}

func (w *wlConn) pollRead(timeoutMs int) (bool, error) {
	fds := []unix.PollFd{{Fd: int32(w.fd), Events: unix.POLLIN}}
	for {
		n, err := unix.Poll(fds, timeoutMs)
		if err == unix.EINTR {
			continue
		}
		if err != nil {
			return false, err
		}
		if n == 0 {
			return false, nil
		}
		if fds[0].Revents&(unix.POLLERR|unix.POLLHUP|unix.POLLNVAL) != 0 && fds[0].Revents&unix.POLLIN == 0 {
			return false, errors.New("wayland connection closed")
		}
		return fds[0].Revents&unix.POLLIN != 0, nil
	}
}

func (w *wlConn) readAvailable() error {
	buf := make([]byte, 64*1024)
	oob := make([]byte, unix.CmsgSpace(4*32))
	for {
		n, oobn, flags, _, err := unix.Recvmsg(w.fd, buf, oob, unix.MSG_DONTWAIT|unix.MSG_CMSG_CLOEXEC)
		if err == unix.EAGAIN || err == unix.EWOULDBLOCK {
			break
		}
		if err == unix.EINTR {
			continue
		}
		if err != nil {
			return err
		}
		if flags&unix.MSG_CTRUNC != 0 {
			return errors.New("wayland control message truncated")
		}
		if oobn > 0 {
			cmsgs, e := unix.ParseSocketControlMessage(oob[:oobn])
			if e == nil {
				for _, c := range cmsgs {
					if fds, e := unix.ParseUnixRights(&c); e == nil {
						w.fds = append(w.fds, fds...)
					}
				}
			}
		}
		if n == 0 {
			break
		}
		w.inbuf = append(w.inbuf, buf[:n]...)
		if err := w.dispatchBuffer(); err != nil {
			return err
		}
	}
	return nil
}

type wlArgs struct {
	b   []byte
	off int
	w   *wlConn
}

func (a *wlArgs) u32() uint32 {
	if a.off+4 > len(a.b) {
		return 0
	}
	v := binary.NativeEndian.Uint32(a.b[a.off : a.off+4])
	a.off += 4
	return v
}
func (a *wlArgs) i32() int32 { return int32(a.u32()) }
func (a *wlArgs) fixed() float64 {
	return float64(a.i32()) / 256.0
}
func (a *wlArgs) str() string {
	n := int(a.u32())
	if n <= 0 || a.off+n > len(a.b) {
		a.off = len(a.b)
		return ""
	}
	s := string(a.b[a.off : a.off+n-1])
	a.off += (n + 3) &^ 3
	if a.off > len(a.b) {
		a.off = len(a.b)
	}
	return s
}
func (a *wlArgs) array() []byte {
	n := int(a.u32())
	if n < 0 || a.off+n > len(a.b) {
		a.off = len(a.b)
		return nil
	}
	b := a.b[a.off : a.off+n]
	a.off += (n + 3) &^ 3
	if a.off > len(a.b) {
		a.off = len(a.b)
	}
	return b
}
func (a *wlArgs) fd() int {
	if len(a.w.fds) == 0 {
		return -1
	}
	fd := a.w.fds[0]
	a.w.fds = a.w.fds[1:]
	return fd
}

func (w *wlConn) dispatchBuffer() error {
	for len(w.inbuf) >= 8 {
		obj := binary.NativeEndian.Uint32(w.inbuf[0:4])
		word := binary.NativeEndian.Uint32(w.inbuf[4:8])
		size := int(word >> 16)
		opcode := word & 0xffff
		if size < 8 || size > len(w.inbuf) {
			break
		}
		body := make([]byte, size-8)
		copy(body, w.inbuf[8:size])
		w.inbuf = w.inbuf[size:]
		a := &wlArgs{b: body, w: w}
		if err := w.dispatch(obj, opcode, a); err != nil {
			return err
		}
		if w.fatal != nil {
			return w.fatal
		}
	}
	return nil
}

func (w *wlConn) dispatch(obj, opcode uint32, a *wlArgs) error {
	// Callbacks (wl_callback.done).
	if fn, ok := w.callbacks[obj]; ok {
		if opcode == 0 {
			a.u32()
			delete(w.callbacks, obj)
			fn()
		}
		return nil
	}
	switch obj {
	case wlDisplayID:
		switch opcode {
		case 0: // error
			oid := a.u32()
			code := a.u32()
			msg := a.str()
			w.fatal = fmt.Errorf("wayland protocol error: object %d code %d: %s", oid, code, msg)
			return w.fatal
		case 1: // delete_id
			a.u32()
		}
	case w.registryID:
		switch opcode {
		case 0: // global
			name := a.u32()
			iface := a.str()
			ver := a.u32()
			w.globals[name] = struct {
				name    string
				version uint32
			}{iface, ver}
		case 1:
			a.u32()
		}
	case w.shmID:
		// format
		a.u32()
	case w.wmBaseID:
		if opcode == 0 { // ping
			serial := a.u32()
			_ = w.send(newWLMsg(w.wmBaseID, 3).uint(serial))
		}
	case w.surfaceID:
		switch opcode {
		case 0: // enter(output)
			oid := a.u32()
			_ = oid
		case 1: // leave(output)
			a.u32()
		case 2: // preferred_buffer_scale(factor)
			f := int(a.i32())
			if f > 0 && f != w.scale {
				w.changeScale(f)
			}
		case 3:
			a.u32()
		}
	case w.xdgSurfID:
		if opcode == 0 { // configure(serial)
			serial := a.u32()
			_ = w.send(newWLMsg(w.xdgSurfID, 4).uint(serial))
			w.applyConfigure()
		}
	case w.toplevelID:
		switch opcode {
		case 0: // configure(width,height,states)
			pw, ph := int(a.i32()), int(a.i32())
			a.array()
			if pw > 0 && ph > 0 {
				w.pendingW, w.pendingH = pw, ph
			}
		case 1: // close
			if w.ui != nil {
				w.ui.Close()
			}
		default:
			// configure_bounds / wm_capabilities are ignored.
		}
	case w.seatID:
		switch opcode {
		case 0: // capabilities
			w.handleSeatCaps(a.u32())
		case 1:
			a.str()
		}
	case w.pointerID:
		return w.handlePointer(opcode, a)
	case w.keyboardID:
		return w.handleKeyboard(opcode, a)
	case w.cursorDevID:
		// no events
	default:
		// wl_output events (used for scale detection on older compositors).
		if out, ok := w.outputs[obj]; ok {
			switch opcode {
			case 2: // done
			case 3: // scale(factor)
				f := int(a.i32())
				if f > 0 {
					out.scale = f
					if w.compositorV < 6 && w.scale != f {
						w.changeScale(f)
					}
				}
			}
			return nil
		}
		// Buffer release events arrive on dynamically allocated buffer ids.
		if b, ok := w.bufferByID(obj); ok {
			if opcode == 0 {
				w.releaseBuffer(b)
			}
		}
	}
	return nil
}

func (w *wlConn) bufferByID(id uint32) (*wlBuffer, bool) {
	for _, b := range w.shmPool {
		if b.id == id {
			return b, true
		}
	}
	return nil, false
}

func (w *wlConn) releaseBuffer(b *wlBuffer) {
	b.busy = false
	if b.stale {
		_ = w.send(newWLMsg(b.id, 0))
		if len(b.data) > 0 {
			_ = unix.Munmap(b.data)
			b.data = nil
		}
		w.dropBufferRef(b)
	}
}

func (w *wlConn) dropBufferRef(b *wlBuffer) {
	for i, x := range w.shmPool {
		if x == b {
			w.shmPool = append(w.shmPool[:i], w.shmPool[i+1:]...)
			return
		}
	}
}

func (w *wlConn) handleSeatCaps(caps uint32) {
	if caps&1 != 0 && w.pointerID == 0 { // pointer
		w.pointerID = allocID(w)
		_ = w.send(newWLMsg(w.seatID, 0).newID(w.pointerID))
		if w.cursorMgrID != 0 {
			w.cursorDevID = allocID(w)
			_ = w.send(newWLMsg(w.cursorMgrID, 1).newID(w.cursorDevID).uint(w.pointerID))
		}
	}
	if caps&2 != 0 && w.keyboardID == 0 { // keyboard
		w.keyboardID = allocID(w)
		_ = w.send(newWLMsg(w.seatID, 1).newID(w.keyboardID))
	}
}

func (w *wlConn) applyConfigure() {
	w.redraw = true
	if w.pendingW > 0 && w.pendingH > 0 {
		if w.pendingW != w.winW || w.pendingH != w.winH {
			w.winW, w.winH = w.pendingW, w.pendingH
			w.dropPool()
		}
		w.pendingW, w.pendingH = 0, 0
	}
	w.configured = true
	if w.ui != nil {
		w.ui.Resize(w.winW, w.winH, w.scale)
	}
}

func (w *wlConn) changeScale(factor int) {
	w.redraw = true
	w.scale = factor
	if w.ui != nil {
		w.ui.Resize(w.winW, w.winH, factor)
	}
	w.dropPool()
}

func (w *wlConn) dropPool() {
	for _, b := range w.shmPool {
		if b.shmBuf {
			continue
		}
		if b.busy {
			b.stale = true
			continue
		}
		_ = w.send(newWLMsg(b.id, 0))
		if len(b.data) > 0 {
			_ = unix.Munmap(b.data)
			b.data = nil
		}
	}
	kept := w.shmPool[:0]
	for _, b := range w.shmPool {
		if b.busy && b.stale && !b.shmBuf {
			kept = append(kept, b)
		}
	}
	w.shmPool = kept
}

func (w *wlConn) handlePointer(opcode uint32, a *wlArgs) error {
	if opcode <= 4 {
		w.redraw = true
	}
	switch opcode {
	case 0: // enter(serial, surface, sx, sy)
		serial := a.u32()
		a.u32()
		x, y := a.fixed(), a.fixed()
		w.pointerFocused = true
		w.ptrSerial = serial
		w.ptrX, w.ptrY = x, y
		w.updateCursor(true)
		if w.fallbackCursor {
			w.setFallbackCursor(serial)
		}
		if w.ui != nil {
			w.ui.HandleEvent(Event{Type: EvEnter, X: x, Y: y})
		}
	case 1: // leave(serial, surface)
		a.u32()
		a.u32()
		w.pointerFocused = false
		if w.fallbackCursor && w.pointerID != 0 {
			_ = w.send(newWLMsg(w.pointerID, 0).uint(w.ptrSerial).newID(0).int(0).int(0))
		}
		if w.ui != nil {
			w.ui.HandleEvent(Event{Type: EvLeave})
		}
	case 2: // motion(time, sx, sy)
		a.u32()
		x, y := a.fixed(), a.fixed()
		w.ptrX, w.ptrY = x, y
		if w.ui != nil {
			w.ui.HandleEvent(Event{Type: EvMotion, X: x, Y: y})
		}
	case 3: // button(serial, time, button, state)
		serial := a.u32()
		a.u32()
		btn := a.u32()
		state := a.u32()
		w.ptrSerial = serial
		if btn == 0x110 { // BTN_LEFT
			if state == 1 {
				if w.ui != nil {
					w.ui.HandleEvent(Event{Type: EvDown, X: w.ptrX, Y: w.ptrY, Shift: w.shiftDown})
				}
			} else {
				if w.ui != nil {
					w.ui.HandleEvent(Event{Type: EvUp, X: w.ptrX, Y: w.ptrY})
				}
			}
		} else if btn == 0x111 && state == 1 { // BTN_RIGHT
			if w.ui != nil {
				w.ui.HandleEvent(Event{Type: EvDown, X: w.ptrX, Y: w.ptrY, Right: true, Shift: w.shiftDown})
			}
		}
	case 4: // axis(time, axis, value)
		a.u32()
		axis := a.u32()
		val := a.fixed()
		delta, horizontal := waylandWheelStep(axis, val)
		if w.ui != nil {
			w.ui.HandleEvent(Event{Type: EvWheel, X: w.ptrX, Y: w.ptrY, Delta: delta, Shift: horizontal || w.shiftDown, Ctrl: w.ctrlDown})
		}
	case 5: // frame
	case 6, 7, 8: // axis_source, axis_stop, axis_discrete
	case 9: // axis_value120
		// Ignored; the axis event already carries the value on servers that
		// support both.
	case 10:
	}
	return nil
}

// waylandWheelStep converts a wl_pointer.axis value to the UI's canonical
// wheel convention: positive Delta means wheel up / away from the user (which
// scrolls panes/canvas up; with Ctrl it zooms in), negative means wheel down.
//
// Wayland's vertical axis is positive when scrolling down, so its sign is
// flipped here. The horizontal axis is positive when scrolling right; it is
// reported as a positive Delta with horizontal=true so the UI pans right.
func waylandWheelStep(axis uint32, value float64) (delta float64, horizontal bool) {
	v := value / 10.0
	if v > 3 {
		v = 3
	}
	if v < -3 {
		v = -3
	}
	// Some compositors use small continuous values; preserve them for
	// touchpads but make single wheel detents at least a third of a step.
	if v != 0 && math.Abs(v) < 0.35 {
		if v > 0 {
			v = 0.35
		} else {
			v = -0.35
		}
	}
	if axis == 1 {
		return v, true
	}
	return -v, false
}

func (w *wlConn) handleKeyboard(opcode uint32, a *wlArgs) error {
	if opcode == 3 {
		w.redraw = true
	}
	switch opcode {
	case 0: // keymap(format, fd, size)
		format := a.u32()
		fd := a.fd()
		size := a.u32()
		if fd >= 0 {
			if format == 1 && size > 0 {
				if data, e := unix.Mmap(fd, 0, int(size), unix.PROT_READ, unix.MAP_PRIVATE); e == nil {
					text := string(append([]byte(nil), data...))
					_ = unix.Munmap(data)
					w.xkb = parseXKBKeymap(text)
				}
			} else if format == 0 {
				w.xkb = nil
			}
			_ = unix.Close(fd)
		}
	case 1: // enter(serial, surface, keys)
		a.u32()
		a.u32()
		a.array()
		w.keyboardFocused = true
	case 2: // leave(serial, surface)
		a.u32()
		a.u32()
		w.keyboardFocused = false
		w.shiftDown, w.ctrlDown = false, false
	case 3: // key(serial, time, key, state)
		a.u32()
		a.u32()
		code := a.u32()
		state := a.u32()
		if state == 0 {
			// Release: keep modifier tracking in sync.
			if code == 42 || code == 54 {
				// Modifiers event follows; do nothing here.
			}
			return nil
		}
		if w.ui == nil {
			return nil
		}
		key, runes := w.translateKey(code)
		if key != "" || runes != "" {
			w.ui.HandleEvent(Event{Type: EvKey, Key: key, Runes: runes})
		}
	case 4: // modifiers(serial, depressed, latched, locked, group)
		a.u32()
		dep := a.u32()
		_ = a.u32()
		locked := a.u32()
		_ = a.u32()
		w.shiftDown = dep&1 != 0
		w.ctrlDown = dep&4 != 0
		w.altGr = dep&0x80 != 0
		w.capsLock = locked&2 != 0
	case 5:
		a.i32()
		a.i32()
	}
	return nil
}

// updateCursor sets the cursor shape through cursor-shape-v1 when available.
func (w *wlConn) updateCursor(force bool) {
	if w.cursorDevID == 0 || w.ui == nil || w.ptrSerial == 0 {
		return
	}
	shape := uint32(1) // default
	if w.ui.searchFocused {
		shape = 9 // text
	} else if w.ui.hoverKey != "" {
		shape = 4 // pointer
	}
	if w.ui.dragging || w.ui.draggingSlider {
		shape = 17 // grabbing
	}
	if !force && shape == w.lastCursorShape {
		return
	}
	w.lastCursorShape = shape
	_ = w.send(newWLMsg(w.cursorDevID, 1).uint(w.ptrSerial).uint(shape))
}

// makeShmBuffer creates a wl_shm buffer backed by a memfd and returns it with
// its mmap'ed pixel slice.
func (w *wlConn) makeShmBuffer(pw, ph int) (*wlBuffer, error) {
	if pw <= 0 || ph <= 0 {
		return nil, fmt.Errorf("invalid buffer size %dx%d", pw, ph)
	}
	stride := pw * 4
	size := stride * ph
	fd, err := unix.MemfdCreate("wire-shm", unix.MFD_CLOEXEC)
	if err != nil {
		return nil, err
	}
	defer unix.Close(fd)
	if err := unix.Ftruncate(fd, int64(size)); err != nil {
		return nil, err
	}
	data, err := unix.Mmap(fd, 0, size, unix.PROT_READ|unix.PROT_WRITE, unix.MAP_SHARED)
	if err != nil {
		return nil, err
	}
	poolID := allocID(w)
	bufID := allocID(w)
	if err := w.send(newWLMsg(w.shmID, 0).newID(poolID).int(int32(size)), fd); err != nil {
		_ = unix.Munmap(data)
		return nil, err
	}
	_ = w.send(newWLMsg(poolID, 0).newID(bufID).int(0).int(int32(pw)).int(int32(ph)).int(int32(stride)).uint(wlShmFormatXRGB8888))
	_ = w.send(newWLMsg(poolID, 1))
	return &wlBuffer{id: bufID, data: data, w: pw, h: ph}, nil
}

func (w *wlConn) acquireBuffer(pw, ph int) (*wlBuffer, error) {
	for _, b := range w.shmPool {
		if b.w == pw && b.h == ph && !b.busy && !b.stale {
			return b, nil
		}
	}
	b, err := w.makeShmBuffer(pw, ph)
	if err != nil {
		return nil, err
	}
	w.shmPool = append(w.shmPool, b)
	return b, nil
}

// setFallbackCursor installs a small software arrow cursor on compositors
// without cursor-shape-v1. It is only called when the manager is absent.
func (w *wlConn) setFallbackCursor(serial uint32) {
	if w.cursorSurfaceID == 0 {
		sid := allocID(w)
		w.cursorSurfaceID = sid
		_ = w.send(newWLMsg(w.compositorID, 0).newID(sid))
		b, err := w.makeShmBuffer(24, 24)
		if err == nil {
			// ARGB cursor bitmap: simple arrow.
			arrow := []string{
				"X                       ",
				"XX                      ",
				"X.X                     ",
				"X..X                    ",
				"X...X                   ",
				"X....X                  ",
				"X.....X                 ",
				"X......X                ",
				"X.......X               ",
				"X........X              ",
				"X.........X             ",
				"X..........X            ",
				"X...........X           ",
				"X............X          ",
				"X.............X         ",
				"X..............X        ",
				"X...............X       ",
				"X................X      ",
				"X.................X     ",
				"X..................X    ",
				"X.......XXXXXXXXXXXX    ",
				"X....XXX                ",
				"X..XX                   ",
				"XXX                     ",
			}
			pix := b.data
			for y := 0; y < 24 && y < len(arrow); y++ {
				for x := 0; x < 24 && x < len(arrow[y]); x++ {
					switch arrow[y][x] {
					case 'X':
						i := (y*24 + x) * 4
						pix[i], pix[i+1], pix[i+2], pix[i+3] = 0x10, 0x10, 0x10, 0xff
					case '.':
						i := (y*24 + x) * 4
						pix[i], pix[i+1], pix[i+2], pix[i+3] = 0xff, 0xff, 0xff, 0xff
					}
				}
			}
			w.cursorBufID = b.id
			w.shmPool = append(w.shmPool, b)
			b.busy = false
			b.shmBuf = true
		}
		_ = w.send(newWLMsg(sid, 1).newID(w.cursorBufID).int(0).int(0))
		_ = w.send(newWLMsg(sid, 2).int(0).int(0).int(24).int(24))
		_ = w.send(newWLMsg(sid, 8).int(1))
		_ = w.send(newWLMsg(sid, 6))
	}
	if w.pointerID != 0 && w.cursorSurfaceID != 0 {
		_ = w.send(newWLMsg(w.pointerID, 0).uint(serial).newID(w.cursorSurfaceID).int(2).int(2))
		_ = w.send(newWLMsg(w.cursorSurfaceID, 6))
	}
}

// ---- fixed evdev key mapping (US layout) ----

func waylandKey(code uint32, shift, ctrl, caps bool) (key string, runes string) {
	letter := func(c byte) (string, string) {
		r := rune(c)
		k := string(c)
		if ctrl {
			return "ctrl+" + k, ""
		}
		out := r
		if (shift != caps) && out >= 'a' && out <= 'z' {
			out -= 32
		}
		return k, string(out)
	}
	switch {
	case code >= 16 && code <= 25: // qwertyuiop
		base := "qwertyuiop"[code-16]
		return letter(base)
	case code >= 30 && code <= 38: // asdfghjkl
		return letter("asdfghjkl"[code-30])
	case code >= 44 && code <= 50: // zxcvbnm
		return letter("zxcvbnm"[code-44])
	}
	digit := func(plain, shifted string) (string, string) {
		if ctrl {
			return "ctrl+" + plain, ""
		}
		k := plain
		r := plain
		if shift {
			r = shifted
		}
		return k, r
	}
	switch code {
	case 1:
		return "escape", ""
	case 2:
		return digit("1", "!")
	case 3:
		return digit("2", "@")
	case 4:
		return digit("3", "#")
	case 5:
		return digit("4", "$")
	case 6:
		return digit("5", "%")
	case 7:
		return digit("6", "^")
	case 8:
		return digit("7", "&")
	case 9:
		return digit("8", "*")
	case 10:
		return digit("9", "(")
	case 11:
		return digit("0", ")")
	case 12: // minus
		if shift && !ctrl {
			return "minus", "_"
		}
		return "minus", "-"
	case 13: // equal / plus
		if shift && !ctrl {
			return "plus", "+"
		}
		return "=", "="
	case 14:
		return "backspace", ""
	case 15:
		if shift {
			return "shift+tab", ""
		}
		return "tab", ""
	case 26:
		if shift && !ctrl {
			return "[", "{"
		}
		return "[", "["
	case 27:
		if shift && !ctrl {
			return "]", "}"
		}
		return "]", "]"
	case 28, 96:
		return "return", ""
	case 39:
		if shift && !ctrl {
			return ";", ":"
		}
		return ";", ";"
	case 40:
		if shift && !ctrl {
			return "'", `"`
		}
		return "'", "'"
	case 41:
		if shift && !ctrl {
			return "`", "~"
		}
		return "`", "`"
	case 43:
		if shift && !ctrl {
			return `\`, "|"
		}
		return `\`, `\`
	case 51:
		if shift && !ctrl {
			return ",", "<"
		}
		return ",", ","
	case 52:
		if shift && !ctrl {
			return ".", ">"
		}
		return ".", "."
	case 53: // slash / question
		if ctrl {
			return "ctrl+/", ""
		}
		if shift {
			return "?", "?"
		}
		return "/", "/"
	case 57:
		return "space", " "
	case 74:
		return "minus", ""
	case 78:
		return "plus", ""
	case 82:
		return "0", "0"
	case 98:
		return "/", ""
	case 55:
		return "*", "*"
	case 102:
		return "home", ""
	case 103:
		return "up", ""
	case 104:
		return "pgup", ""
	case 105:
		return "left", ""
	case 106:
		return "right", ""
	case 107:
		return "end", ""
	case 108:
		return "down", ""
	case 109:
		return "pgdown", ""
	}
	return "", ""
}

// ---- connection and window ----

func wlConnect() (*wlConn, error) {
	w := &wlConn{
		nextID:    2,
		callbacks: map[uint32]func(){},
		globals: map[uint32]struct {
			name    string
			version uint32
		}{},
		outputs: map[uint32]*wlOutput{},
		scale:   1,
	}
	if s := os.Getenv("WAYLAND_SOCKET"); s != "" {
		fd, err := strconv.Atoi(s)
		if err != nil {
			return nil, fmt.Errorf("invalid WAYLAND_SOCKET: %w", err)
		}
		w.fd = fd
		return w, nil
	}
	name := os.Getenv("WAYLAND_DISPLAY")
	if name == "" {
		name = "wayland-0"
	}
	path := name
	if !strings.HasPrefix(path, "/") {
		dir := os.Getenv("XDG_RUNTIME_DIR")
		if dir == "" {
			return nil, errors.New("XDG_RUNTIME_DIR is not set")
		}
		path = dir + "/" + name
	}
	fd, err := unix.Socket(unix.AF_UNIX, unix.SOCK_STREAM|unix.SOCK_CLOEXEC, 0)
	if err != nil {
		return nil, err
	}
	if err := unix.Connect(fd, &unix.SockaddrUnix{Name: path}); err != nil {
		_ = unix.Close(fd)
		return nil, fmt.Errorf("connect to Wayland display %s: %w", path, err)
	}
	w.fd = fd
	return w, nil
}

func runWayland(g *model.Graph, opts Options) error {
	w, err := wlConnect()
	if err != nil {
		return err
	}
	defer func() {
		if w.fd > 2 {
			_ = unix.Close(w.fd)
		}
	}()
	// Registry.
	w.registryID = allocID(w)
	if err := w.send(newWLMsg(wlDisplayID, 1).newID(w.registryID)); err != nil {
		return err
	}
	if err := w.roundtrip(5 * time.Second); err != nil {
		return err
	}
	guiDebug("wayland: initial registry roundtrip ok, %d globals", len(w.globals))
	// Bind required globals.
	findGlobal := func(iface string) (uint32, uint32, bool) {
		for name, gl := range w.globals {
			if gl.name == iface {
				return name, gl.version, true
			}
		}
		return 0, 0, false
	}
	bind := func(name, version uint32) uint32 {
		id := allocID(w)
		iface := w.globals[name].name
		_ = w.send(newWLMsg(w.registryID, 0).uint(name).str(iface).uint(version).newID(id))
		return id
	}
	name, ver, ok := findGlobal("wl_compositor")
	if !ok {
		return errors.New("Wayland compositor does not offer wl_compositor")
	}
	if ver > 6 {
		ver = 6
	}
	if ver < 4 {
		return fmt.Errorf("wl_compositor version %d is too old (need >= 4)", ver)
	}
	w.compositorV = ver
	w.compositorID = bind(name, ver)
	name, ver, ok = findGlobal("wl_shm")
	if !ok {
		return errors.New("Wayland compositor does not offer wl_shm")
	}
	w.shmID = bind(name, 1)
	name, ver, ok = findGlobal("xdg_wm_base")
	if !ok {
		return errors.New("Wayland compositor does not offer xdg_wm_base")
	}
	if ver > 7 {
		ver = 7
	}
	w.wmBaseID = bind(name, ver)
	seatName, seatVer, okSeat := findGlobal("wl_seat")
	if okSeat {
		if seatVer > 5 {
			seatVer = 5
		}
		w.seatID = bind(seatName, seatVer)
	}
	// Optional wl_output objects (track scale for compositors without
	// preferred_buffer_scale).
	for gn, gl := range w.globals {
		if gl.name == "wl_output" {
			v := gl.version
			if v > 2 {
				v = 2
			}
			oid := allocID(w)
			w.outputs[oid] = &wlOutput{id: oid}
			_ = w.send(newWLMsg(w.registryID, 0).uint(gn).str("wl_output").uint(v).newID(oid))
		}
	}
	// Optional cursor-shape manager.
	cmName, cmVer, okCur := findGlobal("wp_cursor_shape_manager_v1")
	if okCur {
		_ = cmVer
		w.cursorMgrID = bind(cmName, 1)
	}
	if err := w.roundtrip(5 * time.Second); err != nil {
		return err
	}
	guiDebug("wayland: bind roundtrip ok, seat=%d cursorMgr=%d", w.seatID, w.cursorMgrID)
	// UI.
	ui, err := NewUI(g, opts)
	if err != nil {
		return err
	}
	w.ui = ui
	w.winW, w.winH = opts.Width, opts.Height
	if w.winW < 1120 {
		w.winW = 1120
	}
	if w.winH < 620 {
		w.winH = 620
	}
	ui.Resize(w.winW, w.winH, w.scale)
	// Create surface, xdg_surface and toplevel.
	w.surfaceID = allocID(w)
	w.xdgSurfID = allocID(w)
	w.toplevelID = allocID(w)
	_ = w.send(newWLMsg(w.compositorID, 0).newID(w.surfaceID))
	_ = w.send(newWLMsg(w.wmBaseID, 2).newID(w.xdgSurfID).uint(w.surfaceID))
	_ = w.send(newWLMsg(w.xdgSurfID, 1).newID(w.toplevelID))
	_ = w.send(newWLMsg(w.toplevelID, 2).str(ui.Title()))
	_ = w.send(newWLMsg(w.toplevelID, 3).str("wire"))
	_ = w.send(newWLMsg(w.toplevelID, 8).int(1120).int(620))
	// Initial empty commit: the compositor responds with configure events.
	_ = w.send(newWLMsg(w.surfaceID, 6))
	if err := w.roundtrip(5 * time.Second); err != nil {
		return err
	}
	guiDebug("wayland: configure roundtrip ok, configured=%v pending=%dx%d window=%dx%d scale=%d pointer=%d kb=%d cursorDev=%d", w.configured, w.pendingW, w.pendingH, w.winW, w.winH, w.scale, w.pointerID, w.keyboardID, w.cursorDevID)
	// If the compositor did not send a configure yet, keep going with the
	// requested size after a short wait.
	if !w.configured {
		w.configured = true
		ui.Resize(w.winW, w.winH, w.scale)
	}
	ui.RebuildForBackend()
	// Initial cursor shape.
	if w.cursorMgrID == 0 {
		w.fallbackCursor = true
	}
	if err := w.roundtrip(1 * time.Second); err != nil {
		guiDebug("wayland: optional roundtrip after configure: %v", err)
	}
	w.fatal = nil
	w.updateCursor(true)
	guiDebug("wayland: entering render loop window=%dx%d scale=%d", w.winW, w.winH, w.scale)

	// Render loop.
	dirty := true
	for !ui.Closed() {
		// Present if possible.
		if dirty && w.configured {
			if w.present() {
				dirty = false
			}
		}
		if ui.Closed() {
			break
		}
		// Poll for events; if we still have a dirty frame waiting for a buffer
		// release, wake up shortly.
		timeout := -1
		if dirty {
			timeout = 8
		}
		ready, err := w.pollRead(timeout)
		if err != nil {
			if ui.Closed() {
				break
			}
			return err
		}
		if ready {
			if err := w.readAvailable(); err != nil && !ui.Closed() {
				return err
			}
			if w.redraw {
				dirty = true
				w.redraw = false
			}
		}
		// Track cursor hover/shape changes after events.
		if w.pointerFocused {
			w.updateCursor(false)
		}
	}
	return nil
}

// present renders the UI and commits a new shm buffer. It returns false when
// no buffer is free (for example while the compositor still holds every
// buffer during a resize or a slow frame).
func (w *wlConn) present() bool {
	if w.ui == nil || w.surfaceID == 0 {
		return false
	}
	pw, ph := w.winW*w.scale, w.winH*w.scale
	buf, err := w.findFreeBuffer(pw, ph)
	if err != nil {
		guiDebug("wayland: acquire buffer: %v", err)
		return false
	}
	if buf == nil {
		return false
	}
	img := w.ui.Render()
	if img == nil || img.Bounds().Dx() != pw || img.Bounds().Dy() != ph {
		return false
	}
	src := img.Pix
	dst := buf.data
	for i, j := 0, 0; i+3 < len(src) && j+3 < len(dst); i, j = i+4, j+4 {
		dst[j+0] = src[i+2]
		dst[j+1] = src[i+1]
		dst[j+2] = src[i+0]
		dst[j+3] = 0xff
	}
	buf.busy = true
	_ = w.send(newWLMsg(w.surfaceID, 8).int(int32(w.scale)))
	_ = w.send(newWLMsg(w.surfaceID, 1).newID(buf.id).int(0).int(0))
	_ = w.send(newWLMsg(w.surfaceID, 9).int(0).int(0).int(int32(pw)).int(int32(ph)))
	_ = w.send(newWLMsg(w.surfaceID, 6))
	return true
}

// findFreeBuffer returns a reusable buffer of the right size or creates one.
// It never blocks: when all existing buffers of that size are busy it returns
// (nil, nil) and the caller retries after a buffer release.
func (w *wlConn) findFreeBuffer(pw, ph int) (*wlBuffer, error) {
	for _, b := range w.shmPool {
		if b.shmBuf || b.stale {
			continue
		}
		if b.w == pw && b.h == ph && !b.busy {
			return b, nil
		}
	}
	// Limit the pool to 3 live buffers; if they are all busy, wait.
	live := 0
	for _, b := range w.shmPool {
		if !b.shmBuf && !b.stale {
			live++
		}
	}
	if live >= 3 {
		return nil, nil
	}
	b, err := w.makeShmBuffer(pw, ph)
	if err != nil {
		return nil, err
	}
	w.shmPool = append(w.shmPool, b)
	return b, nil
}

var _ = image.Rect
