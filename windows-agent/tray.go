package main

import (
	"os"
	"os/exec"
	"runtime"
	"syscall"
	"unsafe"
)

var (
	procRegisterClassExW   = user32.NewProc("RegisterClassExW")
	procCreateWindowExW    = user32.NewProc("CreateWindowExW")
	procDestroyWindow      = user32.NewProc("DestroyWindow")
	procDefWindowProcW     = user32.NewProc("DefWindowProcW")
	procGetMessageW        = user32.NewProc("GetMessageW")
	procTranslateMessage   = user32.NewProc("TranslateMessage")
	procDispatchMessageW   = user32.NewProc("DispatchMessageW")
	procPostQuitMessage    = user32.NewProc("PostQuitMessage")
	procCreatePopupMenu    = user32.NewProc("CreatePopupMenu")
	procDestroyMenu        = user32.NewProc("DestroyMenu")
	procAppendMenuW        = user32.NewProc("AppendMenuW")
	procTrackPopupMenu     = user32.NewProc("TrackPopupMenu")
	procLoadIconW          = user32.NewProc("LoadIconW")
	procCreateIconIndirect = user32.NewProc("CreateIconIndirect")
	procDestroyIcon        = user32.NewProc("DestroyIcon")
	procShellNotifyIconW   = shell32.NewProc("Shell_NotifyIconW")
	procGetModuleHandleW   = kernel32.NewProc("GetModuleHandleW")
)

const (
	wmDestroy       = 0x0002
	wmCommand       = 0x0111
	wmUser          = 0x0400
	wmTrayCallback  = wmUser + 1
	wmLButtonUp     = 0x0202
	wmLButtonDblClk = 0x0203
	wmRButtonUp     = 0x0205

	nimAdd    = 0x00000000
	nimDelete = 0x00000002
	nifMsg    = 0x00000001
	nifIcon   = 0x00000002
	nifTip    = 0x00000004

	mfString      = 0x00000000
	mfSeparator   = 0x00000800
	tpmBottomAln  = 0x0020
	tpmRightBtn   = 0x0002
	tpmNonotify   = 0x0080
	tpmReturnCmd  = 0x0100
	idiApplicaton = 32512

	menuOpen    = 1001
	menuRestart = 1002
	menuRelease = 1003
	menuExit    = 1004
)

type wndClassExW struct {
	CbSize        uint32
	Style         uint32
	LpfnWndProc   uintptr
	CbClsExtra    int32
	CbWndExtra    int32
	HInstance     uintptr
	HIcon         uintptr
	HCursor       uintptr
	HbrBackground uintptr
	LpszMenuName  *uint16
	LpszClassName *uint16
	HIconSm       uintptr
}

type winMsg struct {
	HWnd     uintptr
	Message  uint32
	WParam   uintptr
	LParam   uintptr
	Time     uint32
	Pt       winPoint
	LPrivate uint32
}

type notifyIconDataW struct {
	CbSize           uint32
	HWnd             uintptr
	UID              uint32
	UFlags           uint32
	UCallbackMessage uint32
	HIcon            uintptr
	SzTip            [64]uint16
}

type TrayCallbacks struct {
	OnOpen    func()
	OnRestart func()
	OnRelease func()
	OnExit    func()
}

var (
	trayCB   TrayCallbacks
	trayHWND uintptr
	trayIcon uintptr
)

func createTrayIcon() uintptr {
	const sz = 16
	var colorBits [sz * sz * 4]byte
	var maskBits [sz * 4]byte
	for y := 0; y < sz; y++ {
		for x := 0; x < sz; x++ {
			off := (y*sz + x) * 4
			inRounded := true
			if (x == 0 || x == sz-1) && (y == 0 || y == sz-1) {
				inRounded = false
			}
			if !inRounded {
				maskBits[y*4+x/8] |= 1 << uint(7-(x%8))
				continue
			}
			r, g, b := byte(24), byte(62), byte(156)
			if y > 7 {
				r, g, b = 18, 42, 114
			}
			if x >= 3 && x <= 12 && y >= 4 && y <= 11 {
				if x == 3 || x == 12 || y == 4 || y == 11 {
					r, g, b = 135, 206, 255
				} else {
					r, g, b = 16, 28, 60
				}
			}
			if (x == 7 && y >= 6 && y <= 10) || (x == 8 && y >= 7 && y <= 9) || (x == 9 && y == 8) {
				r, g, b = 245, 250, 255
			}
			colorBits[off] = b
			colorBits[off+1] = g
			colorBits[off+2] = r
			colorBits[off+3] = 255
		}
	}
	var bmi bitmapInfoHeader
	bmi.BiSize = uint32(unsafe.Sizeof(bmi))
	bmi.BiWidth = sz
	bmi.BiHeight = -sz
	bmi.BiPlanes = 1
	bmi.BiBitCount = 32
	var bitsPtr uintptr
	screenDC, _, _ := procGetDC.Call(0)
	if screenDC == 0 {
		h, _, _ := procLoadIconW.Call(0, idiApplicaton)
		return h
	}
	defer func() { _, _, _ = procReleaseDC.Call(0, screenDC) }()
	hbmColor, _, _ := procCreateDIBSection.Call(screenDC, uintptr(unsafe.Pointer(&bmi)), 0, uintptr(unsafe.Pointer(&bitsPtr)), 0, 0)
	if hbmColor == 0 || bitsPtr == 0 {
		h, _, _ := procLoadIconW.Call(0, idiApplicaton)
		return h
	}
	_, _, _ = procRtlMoveMemory.Call(bitsPtr, uintptr(unsafe.Pointer(&colorBits[0])), uintptr(len(colorBits)))
	hbmMask, _, _ := gdi32.NewProc("CreateBitmap").Call(sz, sz, 1, 1, uintptr(unsafe.Pointer(&maskBits[0])))
	if hbmMask == 0 {
		_, _, _ = procDeleteObject.Call(hbmColor)
		h, _, _ := procLoadIconW.Call(0, idiApplicaton)
		return h
	}
	var ii iconInfo
	ii.FIcon = 1
	ii.HbmMask = hbmMask
	ii.HbmColor = hbmColor
	hIcon, _, _ := procCreateIconIndirect.Call(uintptr(unsafe.Pointer(&ii)))
	_, _, _ = procDeleteObject.Call(hbmColor)
	_, _, _ = procDeleteObject.Call(hbmMask)
	if hIcon == 0 {
		h, _, _ := procLoadIconW.Call(0, idiApplicaton)
		return h
	}
	return hIcon
}

func showTrayMenu(hwnd uintptr) {
	menu, _, _ := procCreatePopupMenu.Call()
	if menu == 0 {
		return
	}
	defer func() { _, _, _ = procDestroyMenu.Call(menu) }()
	addItem := func(id uintptr, label string) {
		p, _ := syscall.UTF16PtrFromString(label)
		_, _, _ = procAppendMenuW.Call(menu, mfString, id, uintptr(unsafe.Pointer(p)))
	}
	addItem(menuOpen, "Otwórz panel PCRemote")
	addItem(menuRestart, "Restartuj tunel internetowy")
	addItem(menuRelease, "Zwolnij klawisze i mysz")
	_, _, _ = procAppendMenuW.Call(menu, mfSeparator, 0, 0)
	addItem(menuExit, "Zakończ")

	var pt winPoint
	_, _, _ = procGetCursorPos.Call(uintptr(unsafe.Pointer(&pt)))
	_, _, _ = procSetForegroundWindow.Call(hwnd)
	cmd, _, _ := procTrackPopupMenu.Call(menu, tpmBottomAln|tpmRightBtn|tpmNonotify|tpmReturnCmd, uintptr(pt.X), uintptr(pt.Y), 0, hwnd, 0)
	switch cmd {
	case menuOpen:
		if trayCB.OnOpen != nil {
			go trayCB.OnOpen()
		}
	case menuRestart:
		if trayCB.OnRestart != nil {
			go trayCB.OnRestart()
		}
	case menuRelease:
		if trayCB.OnRelease != nil {
			go trayCB.OnRelease()
		}
	case menuExit:
		if trayCB.OnExit != nil {
			go trayCB.OnExit()
		}
	}
}

var trayWndProc = syscall.NewCallback(func(hwnd, msg, wParam, lParam uintptr) uintptr {
	switch uint32(msg) {
	case wmTrayCallback:
		switch uint32(lParam) {
		case wmLButtonUp, wmLButtonDblClk:
			if trayCB.OnOpen != nil {
				go trayCB.OnOpen()
			}
		case wmRButtonUp:
			showTrayMenu(hwnd)
		}
		return 0
	case wmDestroy:
		_, _, _ = procPostQuitMessage.Call(0)
		return 0
	case wmCommand:
		return 0
	}
	ret, _, _ := procDefWindowProcW.Call(hwnd, msg, wParam, lParam)
	return ret
})

func StartTray(cb TrayCallbacks, ready chan<- struct{}) {
	go func() {
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()
		trayCB = cb
		hInst, _, _ := procGetModuleHandleW.Call(0)
		className, _ := syscall.UTF16PtrFromString("PCRemoteTrayClass")
		var wc wndClassExW
		wc.CbSize = uint32(unsafe.Sizeof(wc))
		wc.LpfnWndProc = trayWndProc
		wc.HInstance = hInst
		wc.LpszClassName = className
		_, _, _ = procRegisterClassExW.Call(uintptr(unsafe.Pointer(&wc)))

		title, _ := syscall.UTF16PtrFromString("PCRemote")
		hwnd, _, _ := procCreateWindowExW.Call(0, uintptr(unsafe.Pointer(className)), uintptr(unsafe.Pointer(title)), 0, 0, 0, 0, 0, 0, 0, hInst, 0)
		trayHWND = hwnd
		if hwnd == 0 {
			if ready != nil {
				close(ready)
			}
			return
		}
		trayIcon = createTrayIcon()
		var nid notifyIconDataW
		nid.CbSize = uint32(unsafe.Sizeof(nid))
		nid.HWnd = hwnd
		nid.UID = 1
		nid.UFlags = nifMsg | nifIcon | nifTip
		nid.UCallbackMessage = wmTrayCallback
		nid.HIcon = trayIcon
		tip, _ := syscall.UTF16FromString("PCRemote - kliknij aby otworzyć")
		copy(nid.SzTip[:], tip)
		_, _, _ = procShellNotifyIconW.Call(nimAdd, uintptr(unsafe.Pointer(&nid)))
		if ready != nil {
			close(ready)
		}

		var m winMsg
		for {
			r, _, _ := procGetMessageW.Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0)
			if r == 0 || int32(r) == -1 {
				break
			}
			_, _, _ = procTranslateMessage.Call(uintptr(unsafe.Pointer(&m)))
			_, _, _ = procDispatchMessageW.Call(uintptr(unsafe.Pointer(&m)))
		}
		_, _, _ = procShellNotifyIconW.Call(nimDelete, uintptr(unsafe.Pointer(&nid)))
		if trayIcon != 0 {
			_, _, _ = procDestroyIcon.Call(trayIcon)
			trayIcon = 0
		}
	}()
}

func StopTray() {
	if trayHWND != 0 {
		_, _, _ = procPostMessageW.Call(trayHWND, wmDestroy, 0, 0)
		trayHWND = 0
	}
}

func OpenAppWindow(targetURL string) {
	candidates := []string{
		`C:\Program Files (x86)\Microsoft\Edge\Application\msedge.exe`,
		`C:\Program Files\Microsoft\Edge\Application\msedge.exe`,
		`C:\Program Files\Google\Chrome\Application\chrome.exe`,
		`C:\Program Files (x86)\Google\Chrome\Application\chrome.exe`,
	}
	for _, bin := range candidates {
		if _, err := os.Stat(bin); err == nil {
			cmd := exec.Command(bin, "--app="+targetURL, "--window-size=1020,740")
			if err := cmd.Start(); err == nil {
				return
			}
		}
	}
	if p, err := exec.LookPath("msedge"); err == nil {
		cmd := exec.Command(p, "--app="+targetURL, "--window-size=1020,740")
		if err := cmd.Start(); err == nil {
			return
		}
	}
	_ = OpenURLOnPC(targetURL)
}
