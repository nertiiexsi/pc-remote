package main

import (
	"crypto/subtle"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"math"
	"mime"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

type Server struct {
	cfg      *ConfigStore
	input    *InputController
	capturer *ScreenCapturer
	tunnel   *TunnelManager

	clientsMu sync.Mutex
	clients   map[*WSConn]struct{}

	rateMu    sync.Mutex
	failures  map[string][]time.Time
	activeWS  atomic.Int64
	lanMode   bool
	startedAt time.Time
}

func NewServer(cfg *ConfigStore, input *InputController, capturer *ScreenCapturer, tunnel *TunnelManager, lanMode bool) *Server {
	return &Server{
		cfg:       cfg,
		input:     input,
		capturer:  capturer,
		tunnel:    tunnel,
		clients:   make(map[*WSConn]struct{}),
		failures:  make(map[string][]time.Time),
		lanMode:   lanMode,
		startedAt: time.Now(),
	}
}

func (s *Server) Routes() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/health", s.handleHealth)
	mux.HandleFunc("/pair", s.handlePairPage)
	mux.HandleFunc("/pair/tunnel", s.handlePairTunnel)
	mux.HandleFunc("/pair/reset-token", s.handlePairResetToken)
	mux.HandleFunc("/ws", s.authMiddleware(s.handleWS))
	mux.HandleFunc("/api/info", s.authMiddleware(s.handleInfo))
	mux.HandleFunc("/api/stats", s.authMiddleware(s.handleStats))
	mux.HandleFunc("/api/monitors", s.authMiddleware(s.handleMonitors))
	mux.HandleFunc("/api/windows", s.authMiddleware(s.handleWindows))
	mux.HandleFunc("/api/windows/action", s.authMiddleware(s.handleWindowAction))
	mux.HandleFunc("/api/processes", s.authMiddleware(s.handleProcesses))
	mux.HandleFunc("/api/processes/kill", s.authMiddleware(s.handleProcessKill))
	mux.HandleFunc("/api/clipboard", s.authMiddleware(s.handleClipboard))
	mux.HandleFunc("/api/open-url", s.authMiddleware(s.handleOpenURL))
	mux.HandleFunc("/api/power", s.authMiddleware(s.handlePower))
	mux.HandleFunc("/api/shortcuts", s.authMiddleware(s.handleShortcuts))
	mux.HandleFunc("/api/shortcuts/run", s.authMiddleware(s.handleShortcutRun))
	mux.HandleFunc("/api/files/roots", s.authMiddleware(s.handleFileRoots))
	mux.HandleFunc("/api/files/list", s.authMiddleware(s.handleFileList))
	mux.HandleFunc("/api/files/download", s.authMiddleware(s.handleFileDownload))
	mux.HandleFunc("/api/files/upload", s.authMiddleware(s.handleFileUpload))
	mux.HandleFunc("/api/files/mkdir", s.authMiddleware(s.handleFileMkdir))
	mux.HandleFunc("/api/files/delete", s.authMiddleware(s.handleFileDelete))
	mux.HandleFunc("/api/files/open", s.authMiddleware(s.handleFileOpen))
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/" && isLocalDirectRequest(r) {
			http.Redirect(w, r, "/pair", http.StatusFound)
			return
		}
		writeJSON(w, http.StatusNotFound, map[string]any{"error": "not found"})
	})
	return securityHeaders(mux)
}

func securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Cache-Control", "no-store")
		next.ServeHTTP(w, r)
	})
}

func clientIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	ip := net.ParseIP(host)
	if ip != nil && ip.IsLoopback() {
		if cf := strings.TrimSpace(r.Header.Get("Cf-Connecting-Ip")); cf != "" {
			return cf
		}
		if xff := strings.TrimSpace(r.Header.Get("X-Forwarded-For")); xff != "" {
			parts := strings.Split(xff, ",")
			return strings.TrimSpace(parts[0])
		}
	}
	return host
}

func isLocalDirectRequest(r *http.Request) bool {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	ip := net.ParseIP(host)
	if ip == nil || !ip.IsLoopback() {
		return false
	}
	proxyHeaders := []string{
		"Cf-Connecting-Ip",
		"Cf-Ray",
		"Cf-Visitor",
		"X-Forwarded-For",
		"X-Forwarded-Host",
		"X-Forwarded-Proto",
		"Forwarded",
		"True-Client-Ip",
	}
	for _, h := range proxyHeaders {
		if r.Header.Get(h) != "" {
			return false
		}
	}
	reqHost := r.Host
	if h, _, splitErr := net.SplitHostPort(r.Host); splitErr == nil {
		reqHost = h
	}
	reqHost = strings.ToLower(strings.Trim(reqHost, "[]"))
	return reqHost == "127.0.0.1" || reqHost == "localhost" || reqHost == "::1"
}

func (s *Server) isRateLimited(ip string) bool {
	s.rateMu.Lock()
	defer s.rateMu.Unlock()
	cutoff := time.Now().Add(-1 * time.Minute)
	arr := s.failures[ip]
	kept := arr[:0]
	for _, t := range arr {
		if t.After(cutoff) {
			kept = append(kept, t)
		}
	}
	if len(kept) == 0 {
		delete(s.failures, ip)
		return false
	}
	s.failures[ip] = kept
	return len(kept) >= 12
}

func (s *Server) recordAuthFailure(ip string) {
	s.rateMu.Lock()
	defer s.rateMu.Unlock()
	s.failures[ip] = append(s.failures[ip], time.Now())
}

func extractToken(r *http.Request) string {
	auth := strings.TrimSpace(r.Header.Get("Authorization"))
	if len(auth) > 7 && strings.EqualFold(auth[:7], "Bearer ") {
		return strings.TrimSpace(auth[7:])
	}
	if t := strings.TrimSpace(r.URL.Query().Get("token")); t != "" {
		return t
	}
	return ""
}

func (s *Server) authMiddleware(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ip := clientIP(r)
		if s.isRateLimited(ip) {
			writeJSON(w, http.StatusTooManyRequests, map[string]any{"error": "too many failed attempts"})
			return
		}
		provided := extractToken(r)
		expected := s.cfg.Get().Token
		if provided == "" || subtle.ConstantTimeCompare([]byte(provided), []byte(expected)) != 1 {
			s.recordAuthFailure(ip)
			writeJSON(w, http.StatusUnauthorized, map[string]any{"error": "unauthorized"})
			return
		}
		next(w, r)
	}
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func readJSON(w http.ResponseWriter, r *http.Request, dst any) error {
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	defer func() { _ = r.Body.Close() }()
	return json.NewDecoder(r.Body).Decode(dst)
}

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "service": "pcremote"})
}

type PairingPayload struct {
	V int    `json:"v"`
	N string `json:"n"`
	U string `json:"u,omitempty"`
	L string `json:"l,omitempty"`
	T string `json:"t"`
}

func (s *Server) BuildPairing() (PairingPayload, string, string) {
	cfg := s.cfg.Get()
	tURL, _, _ := s.tunnel.Info()
	if tURL == "" && cfg.TunnelMode == "named" && cfg.PublicURL != "" {
		tURL = strings.TrimRight(cfg.PublicURL, "/")
	}
	lanURL := ""
	if s.lanMode {
		if ip := DetectLANIP(); ip != "" {
			lanURL = fmt.Sprintf("http://%s:%d", ip, cfg.Port)
		}
	}
	payload := PairingPayload{
		V: 1,
		N: cfg.DeviceName,
		U: tURL,
		L: lanURL,
		T: cfg.Token,
	}
	raw, _ := json.Marshal(payload)
	code := "PCR:" + base64.RawURLEncoding.EncodeToString(raw)
	return payload, string(raw), code
}

func (s *Server) handlePairPage(w http.ResponseWriter, r *http.Request) {
	if !isLocalDirectRequest(r) {
		writeJSON(w, http.StatusForbidden, map[string]any{"error": "local access only"})
		return
	}
	cfg := s.cfg.Get()
	tURL, tStatus, tErr := s.tunnel.Info()
	payload, rawJSON, pairCode := s.BuildPairing()
	qrSVG, qrErr := RenderQRSVG(rawJSON)
	if qrErr != nil {
		qrSVG = "<div style='color:#ff6b6b;padding:20px'>Nie udało się wygenerować QR: " + html.EscapeString(qrErr.Error()) + "</div>"
	}
	statusText := "Wyłączony"
	statusColor := "#94a3b8"
	switch tStatus {
	case "running":
		statusText = "Aktywny (Internet)"
		statusColor = "#22c55e"
	case "starting":
		statusText = "Łączenie..."
		statusColor = "#f59e0b"
	case "missing":
		statusText = "Brak cloudflared"
		statusColor = "#ef4444"
	case "error":
		statusText = "Błąd tunelu"
		statusColor = "#ef4444"
	}
	netURL := payload.U
	if netURL == "" {
		netURL = "Oczekiwanie na adres..."
	}
	lanDisplay := payload.L
	if lanDisplay == "" {
		lanDisplay = "Tryb tylko internet (uruchom z --lan dla Wi-Fi)"
	}
	errHTML := ""
	if tErr != "" {
		errHTML = `<div class="warn">` + html.EscapeString(tErr) + `</div>`
	}
	quickSel := ""
	namedSel := ""
	if cfg.TunnelMode == "named" {
		namedSel = "selected"
	} else {
		quickSel = "selected"
	}
	page := `<!DOCTYPE html>
<html lang="pl">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width,initial-scale=1">
<title>PCRemote - Parowanie</title>
<style>
*{box-sizing:border-box}
body{margin:0;background:#0b1020;color:#e5e7eb;font-family:-apple-system,Segoe UI,Roboto,sans-serif;padding:28px 18px}
.wrap{max-width:860px;margin:0 auto;display:grid;gap:18px}
.card{background:#121a30;border:1px solid #243154;border-radius:18px;padding:22px}
.top{display:flex;justify-content:space-between;align-items:center;flex-wrap:wrap;gap:12px}
h1{margin:0;font-size:24px}
h2{margin:0 0 12px;font-size:17px}
.badge{padding:6px 12px;border-radius:999px;background:#1b2645;font-size:13px;font-weight:600}
.grid{display:grid;grid-template-columns:280px 1fr;gap:22px;align-items:start}
@media(max-width:720px){.grid{grid-template-columns:1fr}}
.qr{background:#fff;padding:12px;border-radius:14px;width:280px;height:280px;display:flex;align-items:center;justify-content:center}
.qr svg{width:100%;height:100%}
label{display:block;font-size:12px;color:#94a3b8;margin:10px 0 4px}
input,select{width:100%;padding:10px 12px;border-radius:10px;border:1px solid #2d3e6b;background:#0b1224;color:#f8fafc;font-size:13px;font-family:monospace}
.row{display:flex;gap:8px;align-items:center}
button{background:#3b82f6;color:#fff;border:0;border-radius:10px;padding:10px 14px;font-weight:600;cursor:pointer;font-size:13px;white-space:nowrap}
button.sec{background:#253358}
button.danger{background:#dc2626}
.warn{margin-top:10px;padding:10px 12px;border-radius:10px;background:#3a1d24;border:1px solid #7f1d1d;color:#fecaca;font-size:13px}
.muted{font-size:13px;color:#94a3b8}
</style>
</head>
<body>
<div class="wrap">
<div class="card top">
<div>
<h1>PCRemote &middot; ` + html.EscapeString(cfg.DeviceName) + `</h1>
<div class="muted">Połączone urządzenia: ` + strconv.FormatInt(s.activeWS.Load(), 10) + ` &middot; Uptime: ` + strconv.FormatInt(int64(time.Since(s.startedAt).Seconds()), 10) + ` s</div>
</div>
<div class="badge" style="color:` + statusColor + `">` + html.EscapeString(statusText) + `</div>
</div>
<div class="card grid">
<div class="qr">` + qrSVG + `</div>
<div>
<h2>Zeskanuj w aplikacji na iPhonie</h2>
<div class="muted">Ten panel działa wyłącznie lokalnie na tym komputerze. Nikomu nie pokazuj tokenu ani kodu QR.</div>
` + errHTML + `
<label>Adres internetowy (Cloudflare Tunnel)</label>
<div class="row"><input id="net" readonly value="` + html.EscapeString(netURL) + `"><button onclick="copyEl('net')">Kopiuj</button></div>
<label>Adres lokalny (Wi-Fi / LAN)</label>
<div class="row"><input id="lan" readonly value="` + html.EscapeString(lanDisplay) + `"><button class="sec" onclick="copyEl('lan')">Kopiuj</button></div>
<label>Token dostępu</label>
<div class="row"><input id="tok" readonly value="` + html.EscapeString(cfg.Token) + `"><button class="sec" onclick="copyEl('tok')">Kopiuj</button></div>
<label>Pełny kod parowania (możesz wkleić w aplikacji)</label>
<div class="row"><input id="pair" readonly value="` + html.EscapeString(pairCode) + `"><button onclick="copyEl('pair')">Kopiuj kod</button></div>
<div class="row" style="margin-top:14px">
<button class="sec" onclick="location.reload()">Odśwież status</button>
<form method="post" action="/pair/reset-token" onsubmit="return confirm('Wygenerować nowy token? Rozłączy to aktualne telefony.')">
<button class="danger" type="submit">Resetuj token</button>
</form>
</div>
</div>
</div>
<div class="card">
<h2>Stały adres tunelu (opcjonalnie)</h2>
<div class="muted">Domyślny Quick Tunnel działa bez logowania, ale zmienia adres po restarcie komputera. Jeśli masz własny Cloudflare Named Tunnel, wpisz jego dane tutaj i uruchom agenta ponownie.</div>
<form method="post" action="/pair/tunnel">
<label>Tryb tunelu</label>
<select name="mode">
<option value="quick" ` + quickSel + `>Quick Tunnel (automatyczny, darmowy)</option>
<option value="named" ` + namedSel + `>Named Tunnel (stały adres)</option>
</select>
<label>Cloudflare Tunnel Token</label>
<input name="tunnel_token" value="` + html.EscapeString(cfg.TunnelToken) + `" placeholder="eyJhIjoi...">
<label>Stały adres publiczny</label>
<input name="public_url" value="` + html.EscapeString(cfg.PublicURL) + `" placeholder="https://pc.twojadomena.pl">
<div style="margin-top:12px"><button type="submit">Zapisz ustawienia tunelu</button></div>
</form>
</div>
</div>
<script>
function copyEl(id){const el=document.getElementById(id);el.select();navigator.clipboard.writeText(el.value);}
` + func() string {
		if tStatus == "starting" || (tURL == "" && tStatus == "running") {
			return "setTimeout(()=>location.reload(),2500);"
		}
		return ""
	}() + `
</script>
</body>
</html>`
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte(page))
}

func (s *Server) handlePairTunnel(w http.ResponseWriter, r *http.Request) {
	if !isLocalDirectRequest(r) {
		writeJSON(w, http.StatusForbidden, map[string]any{"error": "local access only"})
		return
	}
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"error": "method not allowed"})
		return
	}
	_ = r.ParseForm()
	mode := r.FormValue("mode")
	if mode != "named" {
		mode = "quick"
	}
	token := strings.TrimSpace(r.FormValue("tunnel_token"))
	pubURL := strings.TrimRight(strings.TrimSpace(r.FormValue("public_url")), "/")
	_ = s.cfg.SetTunnel(mode, token, pubURL)
	http.Redirect(w, r, "/pair", http.StatusSeeOther)
}

func (s *Server) handlePairResetToken(w http.ResponseWriter, r *http.Request) {
	if !isLocalDirectRequest(r) {
		writeJSON(w, http.StatusForbidden, map[string]any{"error": "local access only"})
		return
	}
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"error": "method not allowed"})
		return
	}
	_, _ = s.cfg.RegenerateToken()
	s.disconnectAllClients()
	http.Redirect(w, r, "/pair", http.StatusSeeOther)
}

func (s *Server) disconnectAllClients() {
	s.clientsMu.Lock()
	var list []*WSConn
	for c := range s.clients {
		list = append(list, c)
	}
	s.clientsMu.Unlock()
	for _, c := range list {
		c.Close()
	}
}

type streamState struct {
	mu      sync.Mutex
	on      bool
	monitor int
	fps     int
	quality int
	scale   float64
	lastAck uint32
	ackAt   time.Time
	seq     uint32
	dirty   bool
}

type wsMessage struct {
	T       string   `json:"t"`
	TS      int64    `json:"ts,omitempty"`
	DX      float64  `json:"dx,omitempty"`
	DY      float64  `json:"dy,omitempty"`
	NX      float64  `json:"nx,omitempty"`
	NY      float64  `json:"ny,omitempty"`
	M       int      `json:"m,omitempty"`
	B       string   `json:"b,omitempty"`
	A       string   `json:"a,omitempty"`
	K       string   `json:"k,omitempty"`
	S       string   `json:"s,omitempty"`
	Keys    []string `json:"keys,omitempty"`
	On      bool     `json:"on,omitempty"`
	FPS     int      `json:"fps,omitempty"`
	Q       int      `json:"q,omitempty"`
	Scale   float64  `json:"scale,omitempty"`
	ID      uint32   `json:"id,omitempty"`
}

func (s *Server) handleWS(w http.ResponseWriter, r *http.Request) {
	conn, err := upgradeWS(w, r)
	if err != nil {
		return
	}
	s.clientsMu.Lock()
	s.clients[conn] = struct{}{}
	s.clientsMu.Unlock()
	s.activeWS.Add(1)

	done := make(chan struct{})
	defer func() {
		close(done)
		s.clientsMu.Lock()
		delete(s.clients, conn)
		s.clientsMu.Unlock()
		s.activeWS.Add(-1)
		s.input.ReleaseAll()
		conn.Close()
	}()

	cfg := s.cfg.Get()
	hello, _ := json.Marshal(map[string]any{
		"t":        "hello",
		"name":     cfg.DeviceName,
		"monitors": ListMonitors(),
		"stats":    GetSystemStats(),
	})
	_ = conn.WriteText(hello)

	st := &streamState{
		monitor: 0,
		fps:     18,
		quality: 60,
		scale:   0.65,
		ackAt:   time.Now(),
	}

	go s.streamLoop(conn, st, done)

	for {
		opcode, data, err := conn.ReadMessage()
		if err != nil {
			return
		}
		if opcode != wsText {
			continue
		}
		var msg wsMessage
		if err := json.Unmarshal(data, &msg); err != nil {
			continue
		}
		switch msg.T {
		case "ping":
			pong, _ := json.Marshal(map[string]any{"t": "pong", "ts": msg.TS})
			_ = conn.WriteText(pong)
		case "mm":
			dx := int32(math.Round(msg.DX))
			dy := int32(math.Round(msg.DY))
			if dx != 0 || dy != 0 {
				s.input.MoveRelative(dx, dy)
			}
		case "ma":
			rect := ResolveCaptureRect(msg.M)
			rw := float64(rect.Right - rect.Left - 1)
			rh := float64(rect.Bottom - rect.Top - 1)
			if rw > 0 && rh > 0 {
				nx := msg.NX
				ny := msg.NY
				if nx < 0 {
					nx = 0
				} else if nx > 1 {
					nx = 1
				}
				if ny < 0 {
					ny = 0
				} else if ny > 1 {
					ny = 1
				}
				px := rect.Left + int32(math.Round(nx*rw))
				py := rect.Top + int32(math.Round(ny*rh))
				s.input.MoveAbsoluteVirtual(px, py)
			}
		case "mb":
			s.input.MouseButton(msg.B, msg.A)
		case "sc":
			s.input.Scroll(int32(math.Round(msg.DX)), int32(math.Round(msg.DY)))
		case "text":
			s.input.TypeText(msg.S)
		case "key":
			s.input.KeyAction(msg.K, msg.A)
		case "combo":
			s.input.KeyCombo(msg.Keys)
		case "rel":
			s.input.ReleaseAll()
		case "ack":
			st.mu.Lock()
			if msg.ID >= st.lastAck || st.lastAck-msg.ID > 100000 {
				st.lastAck = msg.ID
				st.ackAt = time.Now()
			}
			st.mu.Unlock()
		case "stream":
			st.mu.Lock()
			st.on = msg.On
			st.monitor = msg.M
			if msg.FPS > 0 {
				if msg.FPS > 30 {
					msg.FPS = 30
				}
				st.fps = msg.FPS
			}
			if msg.Q > 0 {
				if msg.Q < 25 {
					msg.Q = 25
				} else if msg.Q > 92 {
					msg.Q = 92
				}
				st.quality = msg.Q
			}
			if msg.Scale > 0 {
				if msg.Scale < 0.25 {
					msg.Scale = 0.25
				} else if msg.Scale > 1.0 {
					msg.Scale = 1.0
				}
				st.scale = msg.Scale
			}
			st.dirty = true
			if msg.On {
				st.lastAck = st.seq
				st.ackAt = time.Now()
			}
			st.mu.Unlock()
		}
	}
}

func (s *Server) streamLoop(conn *WSConn, st *streamState, done <-chan struct{}) {
	var prevHash uint64
	lastSent := time.Time{}
	for {
		select {
		case <-done:
			return
		default:
		}
		st.mu.Lock()
		on := st.on
		mon := st.monitor
		fps := st.fps
		q := st.quality
		scale := st.scale
		dirty := st.dirty
		inFlight := int32(st.seq - st.lastAck)
		ackAge := time.Since(st.ackAt)
		if dirty {
			prevHash = 0
			st.dirty = false
		}
		st.mu.Unlock()

		if !on {
			time.Sleep(40 * time.Millisecond)
			continue
		}
		if inFlight >= 2 && ackAge < 1500*time.Millisecond {
			time.Sleep(15 * time.Millisecond)
			continue
		}
		if fps < 1 {
			fps = 1
		}
		interval := time.Second / time.Duration(fps)
		if wait := interval - time.Since(lastSent); wait > 0 {
			time.Sleep(wait)
		}

		jpegBytes, w, h, hash, changed, err := s.capturer.CaptureJPEG(mon, scale, q, prevHash)
		if err != nil {
			time.Sleep(120 * time.Millisecond)
			continue
		}
		if !changed {
			if time.Since(lastSent) < 1200*time.Millisecond {
				time.Sleep(25 * time.Millisecond)
				continue
			}
			jpegBytes, w, h, hash, _, err = s.capturer.CaptureJPEG(mon, scale, q, 0)
			if err != nil || len(jpegBytes) == 0 {
				time.Sleep(80 * time.Millisecond)
				continue
			}
		}
		prevHash = hash

		st.mu.Lock()
		st.seq++
		frameID := st.seq
		st.mu.Unlock()

		packet := make([]byte, 12+len(jpegBytes))
		binary.BigEndian.PutUint32(packet[0:4], frameID)
		binary.BigEndian.PutUint16(packet[4:6], uint16(w))
		binary.BigEndian.PutUint16(packet[6:8], uint16(h))
		binary.BigEndian.PutUint32(packet[8:12], uint32(mon+1))
		copy(packet[12:], jpegBytes)

		if err := conn.WriteBinary(packet); err != nil {
			return
		}
		lastSent = time.Now()
	}
}

func (s *Server) handleInfo(w http.ResponseWriter, r *http.Request) {
	cfg := s.cfg.Get()
	tURL, tStatus, _ := s.tunnel.Info()
	writeJSON(w, http.StatusOK, map[string]any{
		"name":          cfg.DeviceName,
		"tunnel_url":    tURL,
		"tunnel_status": tStatus,
		"monitors":      ListMonitors(),
		"stats":         GetSystemStats(),
		"uptime":        int64(time.Since(s.startedAt).Seconds()),
	})
}

func (s *Server) handleStats(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, GetSystemStats())
}

func (s *Server) handleMonitors(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"monitors": ListMonitors()})
}

func (s *Server) handleWindows(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"windows": ListWindows()})
}

func (s *Server) handleWindowAction(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"error": "method not allowed"})
		return
	}
	var req struct {
		HWND   uint64 `json:"hwnd"`
		Action string `json:"action"`
	}
	if err := readJSON(w, r, &req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "invalid json"})
		return
	}
	if err := ControlWindow(req.HWND, req.Action); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleProcesses(w http.ResponseWriter, r *http.Request) {
	procs, err := ListProcesses()
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"processes": procs})
}

func (s *Server) handleProcessKill(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"error": "method not allowed"})
		return
	}
	var req struct {
		PID uint32 `json:"pid"`
	}
	if err := readJSON(w, r, &req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "invalid json"})
		return
	}
	if err := KillProcess(req.PID); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleClipboard(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		text, err := GetClipboardText()
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"text": text})
	case http.MethodPost:
		var req struct {
			Text  string `json:"text"`
			Paste bool   `json:"paste"`
		}
		if err := readJSON(w, r, &req); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": "invalid json"})
			return
		}
		if err := SetClipboardText(req.Text); err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
			return
		}
		if req.Paste {
			time.Sleep(40 * time.Millisecond)
			s.input.KeyCombo([]string{"ctrl", "v"})
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true})
	default:
		writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"error": "method not allowed"})
	}
}

func (s *Server) handleOpenURL(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"error": "method not allowed"})
		return
	}
	var req struct {
		URL string `json:"url"`
	}
	if err := readJSON(w, r, &req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "invalid json"})
		return
	}
	if err := OpenURLOnPC(req.URL); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handlePower(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"error": "method not allowed"})
		return
	}
	var req struct {
		Action string `json:"action"`
	}
	if err := readJSON(w, r, &req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "invalid json"})
		return
	}
	if err := PowerAction(req.Action); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleShortcuts(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		writeJSON(w, http.StatusOK, map[string]any{"shortcuts": s.cfg.Get().Shortcuts})
	case http.MethodPut, http.MethodPost:
		var req struct {
			Shortcuts []Shortcut `json:"shortcuts"`
		}
		if err := readJSON(w, r, &req); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": "invalid json"})
			return
		}
		if err := s.cfg.SetShortcuts(req.Shortcuts); err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "shortcuts": req.Shortcuts})
	default:
		writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"error": "method not allowed"})
	}
}

func (s *Server) handleShortcutRun(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"error": "method not allowed"})
		return
	}
	var req struct {
		ID string `json:"id"`
	}
	if err := readJSON(w, r, &req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "invalid json"})
		return
	}
	var found *Shortcut
	for _, sc := range s.cfg.Get().Shortcuts {
		if sc.ID == req.ID {
			cp := sc
			found = &cp
			break
		}
	}
	if found == nil {
		writeJSON(w, http.StatusNotFound, map[string]any{"error": "shortcut not found"})
		return
	}
	var err error
	switch strings.ToLower(found.Type) {
	case "combo":
		s.input.KeyCombo(found.Keys)
	case "url":
		err = OpenURLOnPC(found.Value)
	case "launch":
		err = OpenPathOnPC(found.Value)
	case "text":
		s.input.TypeText(found.Value)
	case "cmd":
		err = RunShellCommand(found.Value)
	default:
		err = errors.New("unknown shortcut type")
	}
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

type FileRoot struct {
	Name string `json:"name"`
	Path string `json:"path"`
	Kind string `json:"kind"`
}

func (s *Server) handleFileRoots(w http.ResponseWriter, r *http.Request) {
	var roots []FileRoot
	home, _ := os.UserHomeDir()
	if home != "" {
		known := []struct{ name, rel string }{
			{"Pulpit", "Desktop"},
			{"Pobrane", "Downloads"},
			{"Dokumenty", "Documents"},
			{"Obrazy", "Pictures"},
			{"Wideo", "Videos"},
			{"Muzyka", "Music"},
		}
		for _, k := range known {
			p := filepath.Join(home, k.rel)
			if st, err := os.Stat(p); err == nil && st.IsDir() {
				roots = append(roots, FileRoot{Name: k.name, Path: p, Kind: "folder"})
			}
		}
	}
	for _, d := range ListDrives() {
		roots = append(roots, FileRoot{Name: strings.TrimSuffix(d, "\\"), Path: d, Kind: "drive"})
	}
	writeJSON(w, http.StatusOK, map[string]any{"roots": roots})
}

type FileItem struct {
	Name    string `json:"name"`
	Path    string `json:"path"`
	IsDir   bool   `json:"is_dir"`
	Size    int64  `json:"size"`
	ModUnix int64  `json:"mod_unix"`
}

func cleanFilePath(raw string) (string, error) {
	p := strings.TrimSpace(raw)
	if p == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		return filepath.Clean(home), nil
	}
	if !filepath.IsAbs(p) {
		return "", errors.New("path must be absolute")
	}
	return filepath.Clean(p), nil
}

func (s *Server) handleFileList(w http.ResponseWriter, r *http.Request) {
	dir, err := cleanFilePath(r.URL.Query().Get("path"))
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
		return
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
		return
	}
	items := make([]FileItem, 0, len(entries))
	for _, e := range entries {
		info, infoErr := e.Info()
		if infoErr != nil {
			continue
		}
		items = append(items, FileItem{
			Name:    e.Name(),
			Path:    filepath.Join(dir, e.Name()),
			IsDir:   e.IsDir(),
			Size:    info.Size(),
			ModUnix: info.ModTime().Unix(),
		})
	}
	sort.Slice(items, func(i, j int) bool {
		if items[i].IsDir != items[j].IsDir {
			return items[i].IsDir
		}
		return strings.ToLower(items[i].Name) < strings.ToLower(items[j].Name)
	})
	parent := filepath.Dir(dir)
	if parent == dir {
		parent = ""
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"path":   dir,
		"parent": parent,
		"items":  items,
	})
}

func (s *Server) handleFileDownload(w http.ResponseWriter, r *http.Request) {
	target, err := cleanFilePath(r.URL.Query().Get("path"))
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
		return
	}
	f, err := os.Open(target)
	if err != nil {
		writeJSON(w, http.StatusNotFound, map[string]any{"error": err.Error()})
		return
	}
	defer func() { _ = f.Close() }()
	info, err := f.Stat()
	if err != nil || info.IsDir() {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "not a file"})
		return
	}
	name := filepath.Base(target)
	disp := mime.FormatMediaType("attachment", map[string]string{"filename": name})
	if disp != "" {
		w.Header().Set("Content-Disposition", disp)
	}
	http.ServeContent(w, r, name, info.ModTime(), f)
}

func sanitizeFilename(name string) (string, error) {
	decoded, err := url.PathUnescape(name)
	if err == nil {
		name = decoded
	}
	base := filepath.Base(strings.ReplaceAll(strings.TrimSpace(name), "\\", "/"))
	if base == "" || base == "." || base == ".." {
		return "", errors.New("invalid filename")
	}
	invalid := `<>:"/\|?*`
	var sb strings.Builder
	for _, r := range base {
		if r < 32 || strings.ContainsRune(invalid, r) {
			sb.WriteByte('_')
		} else {
			sb.WriteRune(r)
		}
	}
	return sb.String(), nil
}

func uniqueTargetPath(dir, name string) string {
	target := filepath.Join(dir, name)
	if _, err := os.Stat(target); os.IsNotExist(err) {
		return target
	}
	ext := filepath.Ext(name)
	stem := strings.TrimSuffix(name, ext)
	for i := 1; i < 1000; i++ {
		cand := filepath.Join(dir, fmt.Sprintf("%s (%d)%s", stem, i, ext))
		if _, err := os.Stat(cand); os.IsNotExist(err) {
			return cand
		}
	}
	return filepath.Join(dir, fmt.Sprintf("%s_%d%s", stem, time.Now().Unix(), ext))
}

func (s *Server) handleFileUpload(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost && r.Method != http.MethodPut {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"error": "method not allowed"})
		return
	}
	const maxUpload = 512 << 20
	r.Body = http.MaxBytesReader(w, r.Body, maxUpload)
	defer func() { _ = r.Body.Close() }()

	dirRaw := r.URL.Query().Get("dir")
	if dirRaw == "" {
		home, _ := os.UserHomeDir()
		dirRaw = filepath.Join(home, "Downloads", "PCRemote")
	}
	dir, err := cleanFilePath(dirRaw)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
		return
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
		return
	}

	var src io.Reader
	rawName := r.Header.Get("X-Filename")
	if rawName == "" {
		rawName = r.URL.Query().Get("name")
	}

	ct := r.Header.Get("Content-Type")
	if strings.HasPrefix(strings.ToLower(ct), "multipart/form-data") {
		mr, mrErr := r.MultipartReader()
		if mrErr != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": mrErr.Error()})
			return
		}
		var filePart io.Reader
		for {
			part, pErr := mr.NextPart()
			if pErr == io.EOF {
				break
			}
			if pErr != nil {
				writeJSON(w, http.StatusBadRequest, map[string]any{"error": pErr.Error()})
				return
			}
			if part.FormName() == "file" {
				if rawName == "" {
					rawName = part.FileName()
				}
				filePart = part
				break
			}
			_ = part.Close()
		}
		if filePart == nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": "missing file part"})
			return
		}
		src = filePart
	} else {
		src = r.Body
	}

	name, err := sanitizeFilename(rawName)
	if err != nil {
		name = fmt.Sprintf("upload_%d.bin", time.Now().Unix())
	}
	target := uniqueTargetPath(dir, name)
	out, err := os.Create(target)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
		return
	}
	written, copyErr := io.Copy(out, src)
	closeErr := out.Close()
	if copyErr != nil || closeErr != nil {
		_ = os.Remove(target)
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": "upload failed"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":    true,
		"path":  target,
		"name":  filepath.Base(target),
		"bytes": written,
	})
}

func (s *Server) handleFileMkdir(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"error": "method not allowed"})
		return
	}
	var req struct {
		Dir  string `json:"dir"`
		Name string `json:"name"`
	}
	if err := readJSON(w, r, &req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "invalid json"})
		return
	}
	dir, err := cleanFilePath(req.Dir)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
		return
	}
	name, err := sanitizeFilename(req.Name)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
		return
	}
	target := filepath.Join(dir, name)
	if err := os.MkdirAll(target, 0o755); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "path": target})
}

func (s *Server) handleFileDelete(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"error": "method not allowed"})
		return
	}
	var req struct {
		Path string `json:"path"`
	}
	if err := readJSON(w, r, &req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "invalid json"})
		return
	}
	target, err := cleanFilePath(req.Path)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
		return
	}
	if len(target) <= 3 {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "cannot delete drive root"})
		return
	}
	if err := os.RemoveAll(target); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleFileOpen(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"error": "method not allowed"})
		return
	}
	var req struct {
		Path string `json:"path"`
	}
	if err := readJSON(w, r, &req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "invalid json"})
		return
	}
	target, err := cleanFilePath(req.Path)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
		return
	}
	if err := OpenPathOnPC(target); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}
