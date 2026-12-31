package main

import (
	"encoding/binary"
	"math"
	"strings"
	"sync"
	"syscall"
	"time"
	"unicode/utf16"
	"unsafe"
)

var (
	user32                  = syscall.NewLazyDLL("user32.dll")
	kernel32                = syscall.NewLazyDLL("kernel32.dll")
	gdi32                   = syscall.NewLazyDLL("gdi32.dll")
	powrprof                = syscall.NewLazyDLL("powrprof.dll")
	psapi                   = syscall.NewLazyDLL("psapi.dll")
	shell32                 = syscall.NewLazyDLL("shell32.dll")
	procSendInput           = user32.NewProc("SendInput")
	procGetSystemMetrics    = user32.NewProc("GetSystemMetrics")
	procSetProcessDpiCtx    = user32.NewProc("SetProcessDpiAwarenessContext")
	procSetProcessDPIAware  = user32.NewProc("SetProcessDPIAware")
	procMapVirtualKeyW      = user32.NewProc("MapVirtualKeyW")
	procGetCursorPos        = user32.NewProc("GetCursorPos")
	procGetCursorInfo       = user32.NewProc("GetCursorInfo")
	procDrawIconEx          = user32.NewProc("DrawIconEx")
	procGetIconInfo         = user32.NewProc("GetIconInfo")
	procDeleteObject        = gdi32.NewProc("DeleteObject")
	procGetDC               = user32.NewProc("GetDC")
	procReleaseDC           = user32.NewProc("ReleaseDC")
	procCreateCompatibleDC  = gdi32.NewProc("CreateCompatibleDC")
	procDeleteDC            = gdi32.NewProc("DeleteDC")
	procCreateDIBSection    = gdi32.NewProc("CreateDIBSection")
	procSelectObject        = gdi32.NewProc("SelectObject")
	procBitBlt              = gdi32.NewProc("BitBlt")
	procEnumDisplayMonitors = user32.NewProc("EnumDisplayMonitors")
	procGetMonitorInfoW     = user32.NewProc("GetMonitorInfoW")
)

const (
	inputMouse    = 0
	inputKeyboard = 1

	mouseEventMove        = 0x0001
	mouseEventLeftDown    = 0x0002
	mouseEventLeftUp      = 0x0004
	mouseEventRightDown   = 0x0008
	mouseEventRightUp     = 0x0010
	mouseEventMiddleDown  = 0x0020
	mouseEventMiddleUp    = 0x0040
	mouseEventWheel       = 0x0800
	mouseEventHWheel      = 0x1000
	mouseEventVirtualDesk = 0x4000
	mouseEventAbsolute    = 0x8000

	keyEventExtended = 0x0001
	keyEventKeyUp    = 0x0002
	keyEventUnicode  = 0x0004

	smXVirtualScreen  = 76
	smYVirtualScreen  = 77
	smCXVirtualScreen = 78
	smCYVirtualScreen = 79
)

type winInput struct {
	typ  uint32
	pad  uint32
	data [32]byte
}

type InputController struct {
	mu          sync.Mutex
	heldKeys    map[uint16]bool
	heldButtons map[string]bool
}

func NewInputController() *InputController {
	return &InputController{
		heldKeys:    make(map[uint16]bool),
		heldButtons: make(map[string]bool),
	}
}

func initDPIAwareness() {
	if procSetProcessDpiCtx.Find() == nil {
		ctx := ^uintptr(3)
		r, _, _ := procSetProcessDpiCtx.Call(ctx)
		if r != 0 {
			return
		}
	}
	if procSetProcessDPIAware.Find() == nil {
		_, _, _ = procSetProcessDPIAware.Call()
	}
}

func sendWinInputs(inputs []winInput) {
	if len(inputs) == 0 {
		return
	}
	_, _, _ = procSendInput.Call(
		uintptr(len(inputs)),
		uintptr(unsafe.Pointer(&inputs[0])),
		unsafe.Sizeof(inputs[0]),
	)
}

func makeMouseInput(dx, dy int32, mouseData, flags uint32) winInput {
	var in winInput
	in.typ = inputMouse
	binary.LittleEndian.PutUint32(in.data[0:4], uint32(dx))
	binary.LittleEndian.PutUint32(in.data[4:8], uint32(dy))
	binary.LittleEndian.PutUint32(in.data[8:12], mouseData)
	binary.LittleEndian.PutUint32(in.data[12:16], flags)
	return in
}

func makeKeyInput(vk, scan uint16, flags uint32) winInput {
	var in winInput
	in.typ = inputKeyboard
	binary.LittleEndian.PutUint16(in.data[0:2], vk)
	binary.LittleEndian.PutUint16(in.data[2:4], scan)
	binary.LittleEndian.PutUint32(in.data[4:8], flags)
	return in
}

func isExtendedKey(vk uint16) bool {
	switch vk {
	case 0x21, 0x22, 0x23, 0x24, 0x25, 0x26, 0x27, 0x28, 0x2C, 0x2D, 0x2E, 0x5B, 0x5C, 0x5D, 0xA3, 0xA5:
		return true
	}
	return false
}

func (ic *InputController) MoveRelative(dx, dy int32) {
	sendWinInputs([]winInput{makeMouseInput(dx, dy, 0, mouseEventMove)})
}

func (ic *InputController) MoveAbsoluteVirtual(px, py int32) {
	vx, _, _ := procGetSystemMetrics.Call(smXVirtualScreen)
	vy, _, _ := procGetSystemMetrics.Call(smYVirtualScreen)
	vw, _, _ := procGetSystemMetrics.Call(smCXVirtualScreen)
	vh, _, _ := procGetSystemMetrics.Call(smCYVirtualScreen)
	w := int32(vw)
	h := int32(vh)
	if w <= 1 || h <= 1 {
		return
	}
	normX := int32(math.Round(float64(px-int32(vx)) * 65535.0 / float64(w-1)))
	normY := int32(math.Round(float64(py-int32(vy)) * 65535.0 / float64(h-1)))
	if normX < 0 {
		normX = 0
	} else if normX > 65535 {
		normX = 65535
	}
	if normY < 0 {
		normY = 0
	} else if normY > 65535 {
		normY = 65535
	}
	sendWinInputs([]winInput{makeMouseInput(normX, normY, 0, mouseEventMove|mouseEventAbsolute|mouseEventVirtualDesk)})
}

func (ic *InputController) MouseButton(button, action string) {
	var downFlag, upFlag uint32
	btn := strings.ToLower(button)
	switch btn {
	case "left", "l", "":
		btn = "left"
		downFlag = mouseEventLeftDown
		upFlag = mouseEventLeftUp
	case "right", "r":
		btn = "right"
		downFlag = mouseEventRightDown
		upFlag = mouseEventRightUp
	case "middle", "m":
		btn = "middle"
		downFlag = mouseEventMiddleDown
		upFlag = mouseEventMiddleUp
	default:
		return
	}
	ic.mu.Lock()
	defer ic.mu.Unlock()
	switch strings.ToLower(action) {
	case "down":
		ic.heldButtons[btn] = true
		sendWinInputs([]winInput{makeMouseInput(0, 0, 0, downFlag)})
	case "up":
		delete(ic.heldButtons, btn)
		sendWinInputs([]winInput{makeMouseInput(0, 0, 0, upFlag)})
	case "dblclick", "double":
		delete(ic.heldButtons, btn)
		sendWinInputs([]winInput{
			makeMouseInput(0, 0, 0, downFlag),
			makeMouseInput(0, 0, 0, upFlag),
		})
		time.Sleep(35 * time.Millisecond)
		sendWinInputs([]winInput{
			makeMouseInput(0, 0, 0, downFlag),
			makeMouseInput(0, 0, 0, upFlag),
		})
	default:
		delete(ic.heldButtons, btn)
		sendWinInputs([]winInput{
			makeMouseInput(0, 0, 0, downFlag),
			makeMouseInput(0, 0, 0, upFlag),
		})
	}
}

func (ic *InputController) Scroll(dx, dy int32) {
	var inputs []winInput
	if dy != 0 {
		inputs = append(inputs, makeMouseInput(0, 0, uint32(dy), mouseEventWheel))
	}
	if dx != 0 {
		inputs = append(inputs, makeMouseInput(0, 0, uint32(dx), mouseEventHWheel))
	}
	sendWinInputs(inputs)
}

func (ic *InputController) TypeText(text string) {
	if text == "" {
		return
	}
	codes := utf16.Encode([]rune(text))
	inputs := make([]winInput, 0, len(codes)*2)
	for _, code := range codes {
		if code == '\r' {
			continue
		}
		if code == '\n' {
			inputs = append(inputs,
				makeKeyInput(0x0D, 0, 0),
				makeKeyInput(0x0D, 0, keyEventKeyUp),
			)
			continue
		}
		inputs = append(inputs,
			makeKeyInput(0, code, keyEventUnicode),
			makeKeyInput(0, code, keyEventUnicode|keyEventKeyUp),
		)
	}
	const chunk = 64
	for i := 0; i < len(inputs); i += chunk {
		end := i + chunk
		if end > len(inputs) {
			end = len(inputs)
		}
		sendWinInputs(inputs[i:end])
	}
}

func resolveVK(name string) (uint16, bool) {
	k := strings.ToLower(strings.TrimSpace(name))
	if len(k) == 1 {
		ch := k[0]
		if ch >= 'a' && ch <= 'z' {
			return uint16(ch - 'a' + 'A'), true
		}
		if ch >= '0' && ch <= '9' {
			return uint16(ch), true
		}
	}
	if vk, ok := vkTable[k]; ok {
		return vk, true
	}
	return 0, false
}

func (ic *InputController) keyFlags(vk uint16, up bool) (uint16, uint32) {
	scanRaw, _, _ := procMapVirtualKeyW.Call(uintptr(vk), 0)
	var flags uint32
	if isExtendedKey(vk) {
		flags |= keyEventExtended
	}
	if up {
		flags |= keyEventKeyUp
	}
	return uint16(scanRaw), flags
}

func (ic *InputController) KeyAction(key, action string) {
	vk, ok := resolveVK(key)
	if !ok {
		if action == "tap" || action == "" {
			ic.TypeText(key)
		}
		return
	}
	ic.mu.Lock()
	defer ic.mu.Unlock()
	switch strings.ToLower(action) {
	case "down":
		scan, flags := ic.keyFlags(vk, false)
		ic.heldKeys[vk] = true
		sendWinInputs([]winInput{makeKeyInput(vk, scan, flags)})
	case "up":
		scan, flags := ic.keyFlags(vk, true)
		delete(ic.heldKeys, vk)
		sendWinInputs([]winInput{makeKeyInput(vk, scan, flags)})
	default:
		scanD, flagsD := ic.keyFlags(vk, false)
		scanU, flagsU := ic.keyFlags(vk, true)
		delete(ic.heldKeys, vk)
		sendWinInputs([]winInput{
			makeKeyInput(vk, scanD, flagsD),
			makeKeyInput(vk, scanU, flagsU),
		})
	}
}

func (ic *InputController) KeyCombo(keys []string) {
	vks := make([]uint16, 0, len(keys))
	for _, name := range keys {
		vk, ok := resolveVK(name)
		if !ok {
			return
		}
		vks = append(vks, vk)
	}
	if len(vks) == 0 {
		return
	}
	inputs := make([]winInput, 0, len(vks)*2)
	for _, vk := range vks {
		scan, flags := ic.keyFlags(vk, false)
		inputs = append(inputs, makeKeyInput(vk, scan, flags))
	}
	for i := len(vks) - 1; i >= 0; i-- {
		vk := vks[i]
		scan, flags := ic.keyFlags(vk, true)
		inputs = append(inputs, makeKeyInput(vk, scan, flags))
	}
	sendWinInputs(inputs)
}

func (ic *InputController) ReleaseAll() {
	ic.mu.Lock()
	defer ic.mu.Unlock()
	var inputs []winInput
	for btn := range ic.heldButtons {
		switch btn {
		case "left":
			inputs = append(inputs, makeMouseInput(0, 0, 0, mouseEventLeftUp))
		case "right":
			inputs = append(inputs, makeMouseInput(0, 0, 0, mouseEventRightUp))
		case "middle":
			inputs = append(inputs, makeMouseInput(0, 0, 0, mouseEventMiddleUp))
		}
	}
	clear(ic.heldButtons)
	for vk := range ic.heldKeys {
		scan, flags := ic.keyFlags(vk, true)
		inputs = append(inputs, makeKeyInput(vk, scan, flags))
	}
	clear(ic.heldKeys)
	sendWinInputs(inputs)
}

var vkTable = map[string]uint16{
	"backspace":   0x08,
	"bs":          0x08,
	"tab":         0x09,
	"enter":       0x0D,
	"return":      0x0D,
	"shift":       0x10,
	"lshift":      0xA0,
	"rshift":      0xA1,
	"ctrl":        0x11,
	"control":     0x11,
	"lctrl":       0xA2,
	"rctrl":       0xA3,
	"alt":         0x12,
	"lalt":        0xA4,
	"ralt":        0xA5,
	"pause":       0x13,
	"capslock":    0x14,
	"esc":         0x1B,
	"escape":      0x1B,
	"space":       0x20,
	"pgup":        0x21,
	"pageup":      0x21,
	"pgdn":        0x22,
	"pagedown":    0x22,
	"end":         0x23,
	"home":        0x24,
	"left":        0x25,
	"up":          0x26,
	"right":       0x27,
	"down":        0x28,
	"printscreen": 0x2C,
	"prtsc":       0x2C,
	"insert":      0x2D,
	"del":         0x2E,
	"delete":      0x2E,
	"win":         0x5B,
	"lwin":        0x5B,
	"meta":        0x5B,
	"cmd":         0x5B,
	"rwin":        0x5C,
	"apps":        0x5D,
	"menu":        0x5D,
	"f1":          0x70,
	"f2":          0x71,
	"f3":          0x72,
	"f4":          0x73,
	"f5":          0x74,
	"f6":          0x75,
	"f7":          0x76,
	"f8":          0x77,
	"f9":          0x78,
	"f10":         0x79,
	"f11":         0x7A,
	"f12":         0x7B,
	"numlock":     0x90,
	"scrolllock":  0x91,
	"mute":        0xAD,
	"volumemute":  0xAD,
	"voldown":     0xAE,
	"volumedown":  0xAE,
	"volup":       0xAF,
	"volumeup":    0xAF,
	"next":        0xB0,
	"nexttrack":   0xB0,
	"prev":        0xB1,
	"prevtrack":   0xB1,
	"stop":        0xB2,
	"play":        0xB3,
	"playpause":   0xB3,
	"plus":        0xBB,
	"equal":       0xBB,
	"comma":       0xBC,
	"minus":       0xBD,
	"period":      0xBE,
	"slash":       0xBF,
	"backtick":    0xC0,
	"semicolon":   0xBA,
	"lbracket":    0xDB,
	"backslash":   0xDC,
	"rbracket":    0xDD,
	"quote":       0xDE,
}
