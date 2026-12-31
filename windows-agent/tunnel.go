package main

import (
	"bufio"
	"context"
	"errors"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
)

var tryCloudflareRe = regexp.MustCompile(`https://[a-zA-Z0-9-]+\.trycloudflare\.com`)

type TunnelManager struct {
	mu      sync.RWMutex
	cmd     *exec.Cmd
	url     string
	status  string
	lastErr string
	onURL   func(string)
	onLog   func(string, string)
}

func NewTunnelManager(onURL func(string)) *TunnelManager {
	return &TunnelManager{
		status: "stopped",
		onURL:  onURL,
	}
}

func (tm *TunnelManager) SetLogger(fn func(string, string)) {
	tm.mu.Lock()
	defer tm.mu.Unlock()
	tm.onLog = fn
}

func (tm *TunnelManager) emitLog(level, msg string) {
	tm.mu.RLock()
	fn := tm.onLog
	tm.mu.RUnlock()
	if fn != nil {
		fn(level, msg)
	}
}

func findCloudflared() (string, error) {
	if p, err := exec.LookPath("cloudflared"); err == nil {
		return p, nil
	}
	exe, err := os.Executable()
	if err == nil {
		local := filepath.Join(filepath.Dir(exe), "cloudflared.exe")
		if _, statErr := os.Stat(local); statErr == nil {
			return local, nil
		}
	}
	if _, statErr := os.Stat("cloudflared.exe"); statErr == nil {
		abs, _ := filepath.Abs("cloudflared.exe")
		return abs, nil
	}
	candidates := []string{
		`C:\Program Files (x86)\cloudflared\cloudflared.exe`,
		`C:\Program Files\cloudflared\cloudflared.exe`,
	}
	for _, c := range candidates {
		if _, err := os.Stat(c); err == nil {
			return c, nil
		}
	}
	return "", errors.New("nie znaleziono cloudflared")
}

func (tm *TunnelManager) Start(ctx context.Context, mode, localURL, tunnelToken, publicURL string) error {
	tm.Stop()
	bin, err := findCloudflared()
	if err != nil {
		tm.mu.Lock()
		tm.status = "missing"
		tm.lastErr = "Brak cloudflared (zainstaluj: winget install --id Cloudflare.cloudflared)"
		tm.mu.Unlock()
		tm.emitLog("error", "Brak cloudflared - zainstaluj: winget install --id Cloudflare.cloudflared")
		return err
	}

	var args []string
	if mode == "named" && strings.TrimSpace(tunnelToken) != "" {
		args = []string{"tunnel", "--no-autoupdate", "--protocol", "http2", "run", "--token", strings.TrimSpace(tunnelToken)}
	} else {
		args = []string{"tunnel", "--no-autoupdate", "--protocol", "http2", "--url", localURL}
	}

	cmd := exec.CommandContext(ctx, bin, args...)
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	stderr, err := cmd.StderrPipe()
	if err != nil {
		return err
	}

	if err := cmd.Start(); err != nil {
		tm.mu.Lock()
		tm.status = "error"
		tm.lastErr = err.Error()
		tm.mu.Unlock()
		return err
	}

	tm.mu.Lock()
	tm.cmd = cmd
	tm.status = "starting"
	tm.lastErr = ""
	if mode == "named" && strings.TrimSpace(publicURL) != "" {
		tm.url = strings.TrimRight(strings.TrimSpace(publicURL), "/")
		tm.status = "running"
	} else {
		tm.url = ""
	}
	tm.mu.Unlock()

	if mode == "named" && strings.TrimSpace(publicURL) != "" && tm.onURL != nil {
		tm.onURL(strings.TrimRight(strings.TrimSpace(publicURL), "/"))
	}

	scan := func(r io.Reader) {
		sc := bufio.NewScanner(r)
		for sc.Scan() {
			line := sc.Text()
			if mode != "named" {
				if match := tryCloudflareRe.FindString(line); match != "" {
					tm.mu.Lock()
					changed := tm.url != match
					tm.url = match
					tm.mu.Unlock()
					if changed && tm.onURL != nil {
						tm.onURL(match)
					}
					if changed {
						tm.emitLog("info", "Przydzielono adres tunelu: "+match)
					}
				}
			}
			low := strings.ToLower(line)
			if strings.Contains(low, "registered tunnel connection") {
				tm.mu.Lock()
				tm.status = "running"
				tm.lastErr = ""
				tm.mu.Unlock()
				tm.emitLog("ok", "Tunel Cloudflare połączony")
			}
			if strings.Contains(low, "failed to") && strings.Contains(low, "err") {
				tm.mu.Lock()
				tm.lastErr = line
				tm.mu.Unlock()
				tm.emitLog("error", line)
			}
		}
	}

	go scan(stdout)
	go scan(stderr)
	go func() {
		waitErr := cmd.Wait()
		tm.mu.Lock()
		if tm.cmd == cmd {
			tm.cmd = nil
			if waitErr != nil && ctx.Err() == nil {
				tm.status = "error"
				tm.lastErr = waitErr.Error()
			} else {
				tm.status = "stopped"
			}
		}
		tm.mu.Unlock()
	}()
	return nil
}

func (tm *TunnelManager) Stop() {
	tm.mu.Lock()
	cmd := tm.cmd
	tm.cmd = nil
	tm.status = "stopped"
	tm.mu.Unlock()
	if cmd != nil && cmd.Process != nil {
		_ = cmd.Process.Kill()
	}
}

func (tm *TunnelManager) Info() (url, status, lastErr string) {
	tm.mu.RLock()
	defer tm.mu.RUnlock()
	return tm.url, tm.status, tm.lastErr
}

func DetectLANIP() string {
	ifaces, err := net.Interfaces()
	if err == nil {
		skipWords := []string{"mullvad", "wireguard", "wintun", "tun", "tap", "vpn", "tailscale", "zerotier", "vethernet", "hyper-v", "vmware", "virtualbox", "bluetooth", "loopback"}
		bestScore := -1
		bestIP := ""
		for _, iface := range ifaces {
			if (iface.Flags&net.FlagUp) == 0 || (iface.Flags&net.FlagLoopback) != 0 {
				continue
			}
			nameLow := strings.ToLower(iface.Name)
			skip := false
			for _, w := range skipWords {
				if strings.Contains(nameLow, w) {
					skip = true
					break
				}
			}
			if skip {
				continue
			}
			addrs, err := iface.Addrs()
			if err != nil {
				continue
			}
			for _, a := range addrs {
				ipNet, ok := a.(*net.IPNet)
				if !ok {
					continue
				}
				ip := ipNet.IP.To4()
				if ip == nil || ip.IsLoopback() || ip.IsLinkLocalUnicast() {
					continue
				}
				score := 0
				if ip[0] == 192 && ip[1] == 168 {
					score = 100
				} else if ip[0] == 172 && ip[1] >= 16 && ip[1] <= 31 {
					score = 70
				} else if ip[0] == 10 {
					score = 40
				} else {
					continue
				}
				if strings.Contains(nameLow, "wi-fi") || strings.Contains(nameLow, "wifi") || strings.Contains(nameLow, "wlan") {
					score += 20
				} else if strings.Contains(nameLow, "ethernet") {
					score += 15
				}
				if score > bestScore {
					bestScore = score
					bestIP = ip.String()
				}
			}
		}
		if bestIP != "" {
			return bestIP
		}
	}
	conn, err := net.Dial("udp", "8.8.8.8:80")
	if err == nil {
		defer func() { _ = conn.Close() }()
		if addr, ok := conn.LocalAddr().(*net.UDPAddr); ok && addr.IP != nil && !addr.IP.IsLoopback() {
			return addr.IP.String()
		}
	}
	return ""
}
