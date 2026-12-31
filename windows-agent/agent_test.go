package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"unsafe"
)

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
}
