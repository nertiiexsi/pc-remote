package main

import (
	"context"
	"flag"
	"fmt"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"
)

func main() {
	initDPIAwareness()

	lanFlag := flag.Bool("lan", true, "enable LAN access")
	noTunnelFlag := flag.Bool("no-tunnel", false, "disable Cloudflare tunnel")
	portFlag := flag.Int("port", 0, "override listen port")
	resetTokenFlag := flag.Bool("reset-token", false, "generate new pairing token")
	openPairFlag := flag.Bool("open-pair", true, "open pairing page in browser")
	flag.Parse()

	cfgStore, err := NewConfigStore("")
	if err != nil {
		fmt.Println("Błąd konfiguracji:", err)
		os.Exit(1)
	}
	if *resetTokenFlag {
		if _, err := cfgStore.RegenerateToken(); err != nil {
			fmt.Println("Błąd resetu tokenu:", err)
			os.Exit(1)
		}
		fmt.Println("Wygenerowano nowy token parowania.")
	}

	cfg := cfgStore.Get()
	port := cfg.Port
	if *portFlag > 0 && *portFlag <= 65535 {
		port = *portFlag
	}

	bindHost := "127.0.0.1"
	if *lanFlag {
		bindHost = "0.0.0.0"
	}
	listenAddr := fmt.Sprintf("%s:%d", bindHost, port)
	localURL := fmt.Sprintf("http://127.0.0.1:%d", port)

	input := NewInputController()
	capturer := NewScreenCapturer()
	defer capturer.Close()

	var srv *Server
	tunnel := NewTunnelManager(func(u string) {
		fmt.Println()
		fmt.Println("Tunel internetowy gotowy:", u)
		if srv != nil {
			_, raw, code := srv.BuildPairing()
			fmt.Println("Kod parowania:", code)
			if ascii, err := RenderQRASCII(raw); err == nil {
				fmt.Println(ascii)
			}
		}
	})
	srv = NewServer(cfgStore, input, capturer, tunnel, *lanFlag)

	httpServer := &http.Server{
		Addr:              listenAddr,
		Handler:           srv.Routes(),
		ReadHeaderTimeout: 10 * time.Second,
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	go func() {
		fmt.Printf("PCRemote startuje na %s (panel: %s/pair)\n", listenAddr, localURL)
		fmt.Printf("Plik konfiguracji: %s\n", cfgStore.Path())
		if err := httpServer.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			fmt.Println("Błąd serwera:", err)
			os.Exit(1)
		}
	}()

	time.Sleep(250 * time.Millisecond)

	if *lanFlag {
		if ip := DetectLANIP(); ip != "" {
			fmt.Printf("Adres Wi-Fi (LAN): http://%s:%d\n", ip, port)
		}
	}

	if !*noTunnelFlag {
		if err := tunnel.Start(ctx, cfg.TunnelMode, localURL, cfg.TunnelToken, cfg.PublicURL); err != nil {
			fmt.Println("Tunel Cloudflare niedostępny:", err)
			fmt.Println("Aby włączyć połączenie przez internet bez VPN, zainstaluj:")
			fmt.Println("  winget install --id Cloudflare.cloudflared")
		} else {
			fmt.Println("Uruchamianie tunelu Cloudflare...")
		}
	} else {
		_, raw, code := srv.BuildPairing()
		fmt.Println("Kod parowania:", code)
		if ascii, err := RenderQRASCII(raw); err == nil {
			fmt.Println(ascii)
		}
	}

	if *openPairFlag {
		go func() {
			time.Sleep(700 * time.Millisecond)
			_ = OpenURLOnPC(localURL + "/pair")
		}()
	}

	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, os.Interrupt, syscall.SIGTERM)
	<-sigCh

	fmt.Println("\nZamykanie PCRemote...")
	cancel()
	tunnel.Stop()
	input.ReleaseAll()
	srv.disconnectAllClients()
	shutCtx, shutCancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer shutCancel()
	_ = httpServer.Shutdown(shutCtx)
}
