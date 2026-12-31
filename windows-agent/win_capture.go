package main

import (
	"bytes"
	"encoding/binary"
	"errors"
	"image"
	"image/jpeg"
	"math"
	"sync"
	"syscall"
	"unsafe"
)

type winRect struct {
	Left   int32
	Top    int32
	Right  int32
	Bottom int32
}

type monitorInfo struct {
	CbSize    uint32
	RcMonitor winRect
	RcWork    winRect
	DwFlags   uint32
}

type MonitorDesc struct {
	Index   int    `json:"index"`
	X       int32  `json:"x"`
	Y       int32  `json:"y"`
	Width   int32  `json:"width"`
	Height  int32  `json:"height"`
	Primary bool   `json:"primary"`
	Name    string `json:"name"`
}

type bitmapInfoHeader struct {
	BiSize          uint32
	BiWidth         int32
	BiHeight        int32
	BiPlanes        uint16
	BiBitCount      uint16
	BiCompression   uint32
	BiSizeImage     uint32
	BiXPelsPerMeter int32
	BiYPelsPerMeter int32
	BiClrUsed       uint32
	BiClrImportant  uint32
}

type winPoint struct {
	X int32
	Y int32
}

type cursorInfo struct {
	CbSize      uint32
	Flags       uint32
	HCursor     uintptr
	PtScreenPos winPoint
}

type iconInfo struct {
	FIcon    uint32
	XHotspot uint32
	YHotspot uint32
	Pad      uint32
	HbmMask  uintptr
	HbmColor uintptr
}

const (
	srccopy        = 0x00CC0020
	captureBlt     = 0x40000000
	cursorShowing  = 0x00000001
	diNormal       = 0x0003
	monitorPrimary = 0x00000001
)

var (
	monitorEnumMu   sync.Mutex
	monitorEnumList []MonitorDesc
	monitorEnumCB   = syscall.NewCallback(func(hMonitor, hdcMonitor, lprcMonitor, dwData uintptr) uintptr {
		var mi monitorInfo
		mi.CbSize = uint32(unsafe.Sizeof(mi))
		r, _, _ := procGetMonitorInfoW.Call(hMonitor, uintptr(unsafe.Pointer(&mi)))
		if r != 0 {
			idx := len(monitorEnumList)
			primary := (mi.DwFlags & monitorPrimary) != 0
			name := "Ekran"
			if primary {
				name = "Główny"
			}
			monitorEnumList = append(monitorEnumList, MonitorDesc{
				Index:   idx,
				X:       mi.RcMonitor.Left,
				Y:       mi.RcMonitor.Top,
				Width:   mi.RcMonitor.Right - mi.RcMonitor.Left,
				Height:  mi.RcMonitor.Bottom - mi.RcMonitor.Top,
				Primary: primary,
				Name:    name,
			})
		}
		return 1
	})
)

func ListMonitors() []MonitorDesc {
	monitorEnumMu.Lock()
	defer monitorEnumMu.Unlock()
	monitorEnumList = nil
	_, _, _ = procEnumDisplayMonitors.Call(0, 0, monitorEnumCB, 0)
	if len(monitorEnumList) == 0 {
		vx, _, _ := procGetSystemMetrics.Call(smXVirtualScreen)
		vy, _, _ := procGetSystemMetrics.Call(smYVirtualScreen)
		vw, _, _ := procGetSystemMetrics.Call(smCXVirtualScreen)
		vh, _, _ := procGetSystemMetrics.Call(smCYVirtualScreen)
		if int32(vw) > 0 && int32(vh) > 0 {
			monitorEnumList = append(monitorEnumList, MonitorDesc{
				Index:   0,
				X:       int32(vx),
				Y:       int32(vy),
				Width:   int32(vw),
				Height:  int32(vh),
				Primary: true,
				Name:    "Główny",
			})
		}
	}
	res := make([]MonitorDesc, len(monitorEnumList))
	copy(res, monitorEnumList)
	return res
}

func ResolveCaptureRect(monitorIndex int) winRect {
	monitors := ListMonitors()
	if monitorIndex < 0 {
		vx, _, _ := procGetSystemMetrics.Call(smXVirtualScreen)
		vy, _, _ := procGetSystemMetrics.Call(smYVirtualScreen)
		vw, _, _ := procGetSystemMetrics.Call(smCXVirtualScreen)
		vh, _, _ := procGetSystemMetrics.Call(smCYVirtualScreen)
		return winRect{
			Left:   int32(vx),
			Top:    int32(vy),
			Right:  int32(vx) + int32(vw),
			Bottom: int32(vy) + int32(vh),
		}
	}
	if monitorIndex < len(monitors) {
		m := monitors[monitorIndex]
		return winRect{
			Left:   m.X,
			Top:    m.Y,
			Right:  m.X + m.Width,
			Bottom: m.Y + m.Height,
		}
	}
	for _, m := range monitors {
		if m.Primary {
			return winRect{
				Left:   m.X,
				Top:    m.Y,
				Right:  m.X + m.Width,
				Bottom: m.Y + m.Height,
			}
		}
	}
	m := monitors[0]
	return winRect{Left: m.X, Top: m.Y, Right: m.X + m.Width, Bottom: m.Y + m.Height}
}

type ScreenCapturer struct {
	mu      sync.Mutex
	buf     bytes.Buffer
	rgba    *image.RGBA
	rawBGRA []byte
	memDC   uintptr
	dib     uintptr
	oldObj  uintptr
	dibBits uintptr
	dibW    int32
	dibH    int32
}

func NewScreenCapturer() *ScreenCapturer {
	return &ScreenCapturer{}
}

func (sc *ScreenCapturer) releaseDIB() {
	if sc.memDC != 0 && sc.oldObj != 0 {
		_, _, _ = procSelectObject.Call(sc.memDC, sc.oldObj)
		sc.oldObj = 0
	}
	if sc.dib != 0 {
		_, _, _ = procDeleteObject.Call(sc.dib)
		sc.dib = 0
	}
	if sc.memDC != 0 {
		_, _, _ = procDeleteDC.Call(sc.memDC)
		sc.memDC = 0
	}
	sc.dibBits = 0
	sc.dibW = 0
	sc.dibH = 0
}

func (sc *ScreenCapturer) Close() {
	sc.mu.Lock()
	defer sc.mu.Unlock()
	sc.releaseDIB()
}

func (sc *ScreenCapturer) ensureDIB(screenDC uintptr, w, h int32) error {
	if sc.memDC != 0 && sc.dib != 0 && sc.dibW == w && sc.dibH == h && sc.dibBits != 0 {
		return nil
	}
	sc.releaseDIB()
	memDC, _, _ := procCreateCompatibleDC.Call(screenDC)
	if memDC == 0 {
		return errors.New("CreateCompatibleDC failed")
	}
	var bmi bitmapInfoHeader
	bmi.BiSize = uint32(unsafe.Sizeof(bmi))
	bmi.BiWidth = w
	bmi.BiHeight = -h
	bmi.BiPlanes = 1
	bmi.BiBitCount = 32
	bmi.BiCompression = 0
	var bitsPtr uintptr
	dib, _, _ := procCreateDIBSection.Call(
		memDC,
		uintptr(unsafe.Pointer(&bmi)),
		0,
		uintptr(unsafe.Pointer(&bitsPtr)),
		0,
		0,
	)
	if dib == 0 || bitsPtr == 0 {
		_, _, _ = procDeleteDC.Call(memDC)
		return errors.New("CreateDIBSection failed")
	}
	oldObj, _, _ := procSelectObject.Call(memDC, dib)
	sc.memDC = memDC
	sc.dib = dib
	sc.oldObj = oldObj
	sc.dibBits = bitsPtr
	sc.dibW = w
	sc.dibH = h
	return nil
}

func (sc *ScreenCapturer) CaptureJPEG(monitorIndex int, scale float64, quality int, prevHash uint64) ([]byte, int, int, uint64, bool, error) {
	sc.mu.Lock()
	defer sc.mu.Unlock()

	rect := ResolveCaptureRect(monitorIndex)
	srcW := rect.Right - rect.Left
	srcH := rect.Bottom - rect.Top
	if srcW <= 0 || srcH <= 0 {
		return nil, 0, 0, 0, false, errors.New("invalid capture bounds")
	}
	if scale < 0.25 {
		scale = 0.25
	} else if scale > 1.0 {
		scale = 1.0
	}
	if quality < 25 {
		quality = 25
	} else if quality > 92 {
		quality = 92
	}

	screenDC, _, _ := procGetDC.Call(0)
	if screenDC == 0 {
		return nil, 0, 0, 0, false, errors.New("GetDC failed")
	}
	defer func() {
		_, _, _ = procReleaseDC.Call(0, screenDC)
	}()

	if err := sc.ensureDIB(screenDC, srcW, srcH); err != nil {
		return nil, 0, 0, 0, false, err
	}

	ok, _, _ := procBitBlt.Call(
		sc.memDC,
		0,
		0,
		uintptr(srcW),
		uintptr(srcH),
		screenDC,
		uintptr(rect.Left),
		uintptr(rect.Top),
		srccopy|captureBlt,
	)
	if ok == 0 {
		ok, _, _ = procBitBlt.Call(
			sc.memDC,
			0,
			0,
			uintptr(srcW),
			uintptr(srcH),
			screenDC,
			uintptr(rect.Left),
			uintptr(rect.Top),
			srccopy,
		)
		if ok == 0 {
			return nil, 0, 0, 0, false, errors.New("BitBlt failed")
		}
	}

	drawCursor(sc.memDC, rect)

	dstW := int(math.Round(float64(srcW) * scale))
	dstH := int(math.Round(float64(srcH) * scale))
	if dstW < 160 {
		dstW = 160
	}
	if dstH < 90 {
		dstH = 90
	}
	if dstW > int(srcW) {
		dstW = int(srcW)
	}
	if dstH > int(srcH) {
		dstH = int(srcH)
	}

	if sc.rgba == nil || sc.rgba.Bounds().Dx() != dstW || sc.rgba.Bounds().Dy() != dstH {
		sc.rgba = image.NewRGBA(image.Rect(0, 0, dstW, dstH))
	}

	rawLen := int(srcW) * int(srcH) * 4
	if len(sc.rawBGRA) != rawLen {
		sc.rawBGRA = make([]byte, rawLen)
	}
	_, _, _ = procRtlMoveMemory.Call(uintptr(unsafe.Pointer(&sc.rawBGRA[0])), sc.dibBits, uintptr(rawLen))
	src := sc.rawBGRA
	dst := sc.rgba.Pix
	sw := int(srcW)
	sh := int(srcH)
	srcStride := sw * 4

	if dstW == sw && dstH == sh {
		for y := 0; y < sh; y++ {
			rowOff := y * srcStride
			for x := 0; x < sw; x++ {
				si := rowOff + x*4
				dst[si] = src[si+2]
				dst[si+1] = src[si+1]
				dst[si+2] = src[si]
				dst[si+3] = 255
			}
		}
	} else {
		xRatio := float64(sw-1) / float64(dstW-1)
		yRatio := float64(sh-1) / float64(dstH-1)
		for y := 0; y < dstH; y++ {
			sy := int(float64(y)*yRatio + 0.5)
			if sy >= sh {
				sy = sh - 1
			}
			sRow := sy * srcStride
			dRow := y * dstW * 4
			for x := 0; x < dstW; x++ {
				sx := int(float64(x)*xRatio + 0.5)
				if sx >= sw {
					sx = sw - 1
				}
				si := sRow + sx*4
				di := dRow + x*4
				dst[di] = src[si+2]
				dst[di+1] = src[si+1]
				dst[di+2] = src[si]
				dst[di+3] = 255
			}
		}
	}

	hash := sampleFrameHash(dst)
	if prevHash != 0 && hash == prevHash {
		return nil, dstW, dstH, hash, false, nil
	}

	sc.buf.Reset()
	if err := jpeg.Encode(&sc.buf, sc.rgba, &jpeg.Options{Quality: quality}); err != nil {
		return nil, 0, 0, 0, false, err
	}
	out := make([]byte, sc.buf.Len())
	copy(out, sc.buf.Bytes())
	return out, dstW, dstH, hash, true, nil
}

func drawCursor(memDC uintptr, rect winRect) {
	var ci cursorInfo
	ci.CbSize = uint32(unsafe.Sizeof(ci))
	r, _, _ := procGetCursorInfo.Call(uintptr(unsafe.Pointer(&ci)))
	if r == 0 || (ci.Flags&cursorShowing) == 0 || ci.HCursor == 0 {
		return
	}
	x := ci.PtScreenPos.X - rect.Left
	y := ci.PtScreenPos.Y - rect.Top
	var ii iconInfo
	if ok, _, _ := procGetIconInfo.Call(ci.HCursor, uintptr(unsafe.Pointer(&ii))); ok != 0 {
		x -= int32(ii.XHotspot)
		y -= int32(ii.YHotspot)
		if ii.HbmMask != 0 {
			_, _, _ = procDeleteObject.Call(ii.HbmMask)
		}
		if ii.HbmColor != 0 {
			_, _, _ = procDeleteObject.Call(ii.HbmColor)
		}
	}
	if x < -64 || y < -64 || x > (rect.Right-rect.Left)+64 || y > (rect.Bottom-rect.Top)+64 {
		return
	}
	_, _, _ = procDrawIconEx.Call(memDC, uintptr(x), uintptr(y), ci.HCursor, 0, 0, 0, 0, diNormal)
}

func sampleFrameHash(pix []byte) uint64 {
	var h uint64 = 14695981039346656037
	n := len(pix)
	if n == 0 {
		return h
	}
	step := n / 1024
	if step < 4 {
		step = 4
	}
	step &= ^3
	for i := 0; i+4 <= n; i += step {
		v := uint64(binary.LittleEndian.Uint32(pix[i : i+4]))
		h ^= v
		h *= 1099511628211
	}
	return h
}
