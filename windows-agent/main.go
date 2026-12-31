package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"sync"
	"syscall"
	"time"
)

func isAlreadyRunning(localURL string) bool {
	tr := &http.Transport{Proxy: nil}
	cl := &http.Client{Transport: tr, Timeout: 900 * time.Millisecond}
	resp, err := cl.Get(localURL + "/health")
	if err != nil {
		return false
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return false
	}
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 256))
	return strings.Contains(string(body), "pcremote")
}

func main() {
	initDPIAwareness()

	lanFlag := flag.Bool("lan", true, "enable LAN access")
	noTunnelFlag := flag.Bool("no-tunnel", false, "disable Cloudflare tunnel")
	portFlag := flag.Int("port", 0, "override listen port")
	resetTokenFlag := flag.Bool("reset-token", false, "generate new pairing token")
	openPairFlag := flag.Bool("open-pair", true, "open desktop ui")
	openUIFlag := flag.Bool("open-ui", true, "open desktop ui")
	flag.Parse()

	shouldOpenUI := *openPairFlag && *openUIFlag

	cfgStore, err := NewConfigStore("")
	if err != nil {
		os.Exit(1)
	}
	if *resetTokenFlag {
		_, _ = cfgStore.RegenerateToken()
	}

	cfg := cfgStore.Get()
	port := cfg.Port
	if *portFlag > 0 && *portFlag <= 65535 {
		port = *portFlag
	}
	localURL := fmt.Sprintf("http://127.0.0.1:%d", port)
	uiURL := localURL + "/ui"

	if isAlreadyRunning(localURL) {
		if shouldOpenUI {
			OpenAppWindow(uiURL)
		}
		return
	}

	bindHost := "127.0.0.1"
	if *lanFlag {
		bindHost = "0.0.0.0"
	}
	listenAddr := fmt.Sprintf("%s:%d", bindHost, port)

	input := NewInputController()
	capturer := NewScreenCapturer()
	defer capturer.Close()

	var srv *Server
	tunnel := NewTunnelManager(nil)
	srv = NewServer(cfgStore, input, capturer, tunnel, *lanFlag)
	srv.listenPort = port
	tunnel.SetLogger(func(level, msg string) {
		srv.logs.Add(level, msg)
	})

	var tunnelMu sync.Mutex
	var tunnelCancel context.CancelFunc

	stopTunnelFn := func() {
		tunnelMu.Lock()
		if tunnelCancel != nil {
			tunnelCancel()
			tunnelCancel = nil
		}
		tunnelMu.Unlock()
		tunnel.Stop()
		srv.logs.Add("info", "Tunel zatrzymany")
	}

	startTunnelFn := func() {
		tunnelMu.Lock()
		if tunnelCancel != nil {
			tunnelCancel()
			tunnelCancel = nil
		}
		tCtx, tCancel := context.WithCancel(context.Background())
		tunnelCancel = tCancel
		tunnelMu.Unlock()
		cur := cfgStore.Get()
		srv.logs.Add("info", "Uruchamianie tunelu Cloudflare ("+cur.TunnelMode+")...")
		if err := tunnel.Start(tCtx, cur.TunnelMode, localURL, cur.TunnelToken, cur.PublicURL); err != nil {
			srv.logs.Add("error", "Nie udało się uruchomić tunelu: "+err.Error())
		}
	}

	quitCh := make(chan struct{}, 1)
	triggerQuit := func() {
		select {
		case quitCh <- struct{}{}:
		default:
		}
	}

	srv.onRestartTunnel = startTunnelFn
	srv.onStopTunnel = stopTunnelFn
	srv.onQuit = triggerQuit

	httpServer := &http.Server{
		Addr:              listenAddr,
		Handler:           srv.Routes(),
		ReadHeaderTimeout: 10 * time.Second,
	}

	srv.logs.Add("ok", "PCRemote uruchomiony na "+listenAddr)
	if *lanFlag {
		if ip := DetectLANIP(); ip != "" {
			srv.logs.Add("info", fmt.Sprintf("Wi-Fi / LAN: http://%s:%d", ip, port))
		}
	}

	go func() {
		if err := httpServer.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			srv.logs.Add("error", "Błąd serwera: "+err.Error())
			triggerQuit()
		}
	}()

	trayReady := make(chan struct{})
	StartTray(TrayCallbacks{
		OnOpen: func() {
			OpenAppWindow(uiURL)
		},
		OnRestart: startTunnelFn,
		OnRelease: func() {
			input.ReleaseAll()
			srv.logs.Add("info", "Zwolniono klawisze i mysz (tray)")
		},
		OnExit: triggerQuit,
	}, trayReady)
	<-trayReady

	if !*noTunnelFlag {
		go startTunnelFn()
	}

	if shouldOpenUI {
		go func() {
			time.Sleep(450 * time.Millisecond)
			OpenAppWindow(uiURL)
		}()
	}

	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, os.Interrupt, syscall.SIGTERM)
	select {
	case <-sigCh:
	case <-quitCh:
	}

	stopTunnelFn()
	StopTray()
	input.ReleaseAll()
	srv.disconnectAllClients()
	shutCtx, shutCancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer shutCancel()
	_ = httpServer.Shutdown(shutCtx)
}
