package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"unsafe"
)

func TestWSHandshakeAccept(t *testing.T) {
	got := wsAcceptKey("dGhlIHNhbXBsZSBub25jZQ==")
	want := "s3pPLMBiTxaQ9kYGzzhZRbK+xOo="
	if got != want {
		t.Fatalf("ws accept=%q want=%q", got, want)
	}
}

func TestStructSizes(t *testing.T) {
	if unsafe.Sizeof(winInput{}) != 40 {
		t.Fatalf("winInput size=%d want 40", unsafe.Sizeof(winInput{}))
	}
	if unsafe.Sizeof(monitorInfo{}) != 40 {
		t.Fatalf("monitorInfo size=%d want 40", unsafe.Sizeof(monitorInfo{}))
	}
	if unsafe.Sizeof(cursorInfo{}) != 24 {
		t.Fatalf("cursorInfo size=%d want 24", unsafe.Sizeof(cursorInfo{}))
	}
	if unsafe.Sizeof(iconInfo{}) != 32 {
		t.Fatalf("iconInfo size=%d want 32", unsafe.Sizeof(iconInfo{}))
	}
	if unsafe.Sizeof(memoryStatusEx{}) != 64 {
		t.Fatalf("memoryStatusEx size=%d want 64", unsafe.Sizeof(memoryStatusEx{}))
	}
	if unsafe.Sizeof(processMemoryCounters{}) != 72 {
		t.Fatalf("processMemoryCounters size=%d want 72", unsafe.Sizeof(processMemoryCounters{}))
	}
	if unsafe.Sizeof(systemPowerStatus{}) != 12 {
		t.Fatalf("systemPowerStatus size=%d want 12", unsafe.Sizeof(systemPowerStatus{}))
	}
	if unsafe.Sizeof(wndClassExW{}) != 80 {
		t.Fatalf("wndClassExW size=%d want 80", unsafe.Sizeof(wndClassExW{}))
	}
	if unsafe.Sizeof(winMsg{}) != 48 {
		t.Fatalf("winMsg size=%d want 48", unsafe.Sizeof(winMsg{}))
	}
	if unsafe.Sizeof(notifyIconDataW{}) != 168 {
		t.Fatalf("notifyIconDataW size=%d want 168", unsafe.Sizeof(notifyIconDataW{}))
	}
}

func TestLocalDirectRequestProtection(t *testing.T) {
	r1 := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:8787/pair", nil)
	r1.RemoteAddr = "127.0.0.1:54321"
	if !isLocalDirectRequest(r1) {
		t.Fatal("expected direct loopback request to be allowed")
	}

	r2 := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:8787/pair", nil)
	r2.RemoteAddr = "127.0.0.1:54321"
	r2.Header.Set("Cf-Connecting-Ip", "1.2.3.4")
	if isLocalDirectRequest(r2) {
		t.Fatal("expected proxied request with Cf-Connecting-Ip to be blocked")
	}

	r3 := httptest.NewRequest(http.MethodGet, "http://example.trycloudflare.com/pair", nil)
	r3.RemoteAddr = "127.0.0.1:54321"
	if isLocalDirectRequest(r3) {
		t.Fatal("expected non-loopback Host to be blocked")
	}
}

func TestAuthAndEndpoints(t *testing.T) {
	tmp := t.TempDir()
	store, err := NewConfigStore(filepath.Join(tmp, "config.json"))
	if err != nil {
		t.Fatal(err)
	}
	srv := NewServer(store, NewInputController(), NewScreenCapturer(), NewTunnelManager(nil), true)
	h := srv.Routes()

	req := httptest.NewRequest(http.MethodGet, "/health", nil)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("health status=%d", rec.Code)
	}

	req = httptest.NewRequest(http.MethodGet, "/api/stats", nil)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("unauth stats status=%d", rec.Code)
	}

	req = httptest.NewRequest(http.MethodGet, "/api/stats", nil)
	req.Header.Set("Authorization", "Bearer "+store.Get().Token)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("auth stats status=%d", rec.Code)
	}
	var st SystemStats
	if err := json.Unmarshal(rec.Body.Bytes(), &st); err != nil {
		t.Fatal(err)
	}
	if st.RAMTotalBytes == 0 {
		t.Fatal("expected non-zero RAM total")
	}

	req = httptest.NewRequest(http.MethodGet, "http://127.0.0.1:8787/pair", nil)
	req.RemoteAddr = "127.0.0.1:55555"
	req.Header.Set("Cf-Ray", "abc123")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("proxied pair status=%d want 403", rec.Code)
	}

	req = httptest.NewRequest(http.MethodGet, "http://127.0.0.1:8787/pair/api/status", nil)
	req.RemoteAddr = "127.0.0.1:55555"
	req.Header.Set("Cf-Connecting-Ip", "1.2.3.4")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("proxied status api=%d want 403", rec.Code)
	}

	req = httptest.NewRequest(http.MethodPost, "http://127.0.0.1:8787/pair/api/token/reset", nil)
	req.RemoteAddr = "127.0.0.1:55555"
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("csrf missing reset status=%d want 403", rec.Code)
	}

	req = httptest.NewRequest(http.MethodGet, "http://127.0.0.1:8787/pair/api/status", nil)
	req.RemoteAddr = "127.0.0.1:55555"
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("local ui status api=%d want 200", rec.Code)
	}
}

func TestSanitizeFilename(t *testing.T) {
	got, err := sanitizeFilename(`../../evil:name?.txt`)
	if err != nil {
		t.Fatal(err)
	}
	if got != "evil_name_.txt" {
		t.Fatalf("got %q want %q", got, "evil_name_.txt")
	}
	got2, err := sanitizeFilename(`C:\foo\bar\zdjęcie.png`)
	if err != nil {
		t.Fatal(err)
	}
	if got2 != "zdjęcie.png" {
		t.Fatalf("got %q want %q", got2, "zdjęcie.png")
	}
}

func TestQRFormatAndVersion(t *testing.T) {
	f := formatInfoBits(0)
	if f != 0x5412 {
		t.Fatalf("formatInfoBits(M,0)=0x%04X want 0x5412", f)
	}
	v7 := versionInfoBits(7)
	if v7 != 0x07C94 {
		t.Fatalf("versionInfoBits(7)=0x%05X want 0x07C94", v7)
	}
	sample := `{"v":1,"n":"DESKTOP-TEST","u":"https://sample-words-here.trycloudflare.com","l":"http://192.168.1.50:8787","t":"AbCdEfGhIjKlMnOpQrStUvWxYz0123456789-_12345"}`
	grid, err := encodeQRBytes([]byte(sample))
	if err != nil {
		t.Fatal(err)
	}
	if len(grid) < 45 || len(grid) != len(grid[0]) {
		t.Fatalf("unexpected qr size %d", len(grid))
	}
	svg, err := RenderQRSVG(sample)
	if err != nil || len(svg) < 200 {
		t.Fatalf("svg render failed err=%v len=%d", err, len(svg))
	}
	msg := []byte{0x40, 0xD1, 0x22, 0x55, 0x77, 0xEC, 0x11, 0xEC, 0x11, 0xEC, 0x11, 0xEC, 0x11, 0xEC, 0x11, 0xEC}
	ec := rsRemainder(msg, 10)
	full := append(append([]byte{}, msg...), ec...)
	root := byte(1)
	for i := 0; i < 10; i++ {
		var eval byte
		for _, b := range full {
			eval = gfMul(eval, root) ^ b
		}
		if eval != 0 {
			t.Fatalf("rs syndrome[%d]=%d want 0", i, eval)
		}
		root = gfMul(root, 2)
	}
	for _, spec := range qrSpecsM {
		size := spec.version*4 + 17
		fixed := make([][]bool, size)
		for y := 0; y < size; y++ {
			fixed[y] = make([]bool, size)
		}
		markFinder := func(ox, oy int) {
			for dy := -1; dy <= 7; dy++ {
				for dx := -1; dx <= 7; dx++ {
					x, y := ox+dx, oy+dy
					if x >= 0 && x < size && y >= 0 && y < size {
						fixed[y][x] = true
					}
				}
			}
		}
		markFinder(0, 0)
		markFinder(size-7, 0)
		markFinder(0, size-7)
		for i := 8; i < size-8; i++ {
			fixed[6][i] = true
			fixed[i][6] = true
		}
		if len(spec.align) > 0 {
			last := len(spec.align) - 1
			for yi, cy := range spec.align {
				for xi, cx := range spec.align {
					if (xi == 0 && yi == 0) || (xi == last && yi == 0) || (xi == 0 && yi == last) {
						continue
					}
					for dy := -2; dy <= 2; dy++ {
						for dx := -2; dx <= 2; dx++ {
							fixed[cy+dy][cx+dx] = true
						}
					}
				}
			}
		}
		for i := 0; i <= 8; i++ {
			fixed[8][i] = true
			fixed[i][8] = true
		}
		for i := size - 8; i < size; i++ {
			fixed[8][i] = true
		}
		for i := size - 7; i < size; i++ {
			fixed[i][8] = true
		}
		fixed[size-8][8] = true
		if spec.version >= 7 {
			for i := 0; i < 18; i++ {
				a := size - 11 + (i % 3)
				b := i / 3
				fixed[b][a] = true
				fixed[a][b] = true
			}
		}
		free := 0
		for y := 0; y < size; y++ {
			for x := 0; x < size; x++ {
				if !fixed[y][x] {
					free++
				}
			}
		}
		totalCW := spec.dataCW + spec.ecPerB*(spec.g1Count+spec.g2Count)
		rem := 0
		if spec.version >= 2 && spec.version <= 6 {
			rem = 7
		}
		want := totalCW*8 + rem
		if free != want {
			t.Fatalf("qr v%d free=%d want=%d", spec.version, free, want)
		}
	}
}
