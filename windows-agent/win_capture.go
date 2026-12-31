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
	yc      *image.YCbCr
	rawBGRA []byte
	sxLUT   []int
	lutSrcW int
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

	cx, cy, ch := drawCursor(sc.memDC, rect)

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
	dstW &= ^1
	dstH &= ^1

	if sc.yc == nil || sc.yc.Rect.Dx() != dstW || sc.yc.Rect.Dy() != dstH {
		sc.yc = image.NewYCbCr(image.Rect(0, 0, dstW, dstH), image.YCbCrSubsampleRatio420)
	}

	rawLen := int(srcW) * int(srcH) * 4
	if len(sc.rawBGRA) != rawLen {
		sc.rawBGRA = make([]byte, rawLen)
	}
	_, _, _ = procRtlMoveMemory.Call(uintptr(unsafe.Pointer(&sc.rawBGRA[0])), sc.dibBits, uintptr(rawLen))
	src := sc.rawBGRA
	sw := int(srcW)
	sh := int(srcH)
	srcStride := sw * 4

	hash := sampleFrameHash(src, cx, cy, ch)
	if prevHash != 0 && hash == prevHash {
		return nil, dstW, dstH, hash, false, nil
	}

	yc := sc.yc
	if len(sc.sxLUT) != dstW || sc.lutSrcW != sw {
		sc.sxLUT = make([]int, dstW)
		sc.lutSrcW = sw
		if dstW == sw {
			for x := 0; x < dstW; x++ {
				sc.sxLUT[x] = x * 4
			}
		} else {
			for x := 0; x < dstW; x++ {
				sc.sxLUT[x] = ((x * sw) / dstW) * 4
			}
		}
	}
	sxLUT := sc.sxLUT
	for y := 0; y < dstH; y++ {
		sy := y
		if dstH != sh {
			sy = (y * sh) / dstH
		}
		sRow := sy * srcStride
		yOff := y * yc.YStride
		if (y & 1) == 0 {
			cOff := (y >> 1) * yc.CStride
			for x := 0; x < dstW; x += 2 {
				si0 := sRow + sxLUT[x]
				si1 := sRow + sxLUT[x+1]
				b0, g0, r0 := int32(src[si0]), int32(src[si0+1]), int32(src[si0+2])
				b1, g1, r1 := int32(src[si1]), int32(src[si1+1]), int32(src[si1+2])
				yc.Y[yOff+x] = byte((19595*r0 + 38470*g0 + 7471*b0 + 1<<15) >> 16)
				yc.Y[yOff+x+1] = byte((19595*r1 + 38470*g1 + 7471*b1 + 1<<15) >> 16)
				ci := cOff + (x >> 1)
				cb := (-11056*r0 - 21712*g0 + 32768*b0 + 257<<15) >> 16
				cr := (32768*r0 - 27440*g0 - 5328*b0 + 257<<15) >> 16
				if cb < 0 {
					cb = 0
				} else if cb > 255 {
					cb = 255
				}
				if cr < 0 {
					cr = 0
				} else if cr > 255 {
					cr = 255
				}
				yc.Cb[ci] = byte(cb)
				yc.Cr[ci] = byte(cr)
			}
		} else {
			for x := 0; x < dstW; x++ {
				si := sRow + sxLUT[x]
				b0, g0, r0 := int32(src[si]), int32(src[si+1]), int32(src[si+2])
				yc.Y[yOff+x] = byte((19595*r0 + 38470*g0 + 7471*b0 + 1<<15) >> 16)
			}
		}
	}

	sc.buf.Reset()
	if err := jpeg.Encode(&sc.buf, yc, &jpeg.Options{Quality: quality}); err != nil {
		return nil, 0, 0, 0, false, err
	}
	out := make([]byte, sc.buf.Len())
	copy(out, sc.buf.Bytes())
	return out, dstW, dstH, hash, true, nil
}

func drawCursor(memDC uintptr, rect winRect) (int32, int32, uintptr) {
	var ci cursorInfo
	ci.CbSize = uint32(unsafe.Sizeof(ci))
	r, _, _ := procGetCursorInfo.Call(uintptr(unsafe.Pointer(&ci)))
	if r == 0 || (ci.Flags&cursorShowing) == 0 || ci.HCursor == 0 {
		return -1, -1, 0
	}
	rawX := ci.PtScreenPos.X - rect.Left
	rawY := ci.PtScreenPos.Y - rect.Top
	x := rawX
	y := rawY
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
		return rawX, rawY, ci.HCursor
	}
	_, _, _ = procDrawIconEx.Call(memDC, uintptr(x), uintptr(y), ci.HCursor, 0, 0, 0, 0, diNormal)
	return rawX, rawY, ci.HCursor
}

func sampleFrameHash(pix []byte, cx, cy int32, ch uintptr) uint64 {
	var h uint64 = 14695981039346656037
	h ^= uint64(uint32(cx)) | (uint64(uint32(cy)) << 32)
	h *= 1099511628211
	h ^= uint64(ch)
	h *= 1099511628211
	n := len(pix)
	if n == 0 {
		return h
	}
	step := n / 8192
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
