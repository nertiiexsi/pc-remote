package main

import (
	"errors"
	"net/url"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"syscall"
	"time"
	"unicode/utf16"
	"unsafe"
)

var (
	procGetSystemTimes          = kernel32.NewProc("GetSystemTimes")
	procGlobalMemoryStatusEx    = kernel32.NewProc("GlobalMemoryStatusEx")
	procGetDiskFreeSpaceExW     = kernel32.NewProc("GetDiskFreeSpaceExW")
	procGetTickCount64          = kernel32.NewProc("GetTickCount64")
	procGetSystemPowerStatus    = kernel32.NewProc("GetSystemPowerStatus")
	procOpenProcess             = kernel32.NewProc("OpenProcess")
	procTerminateProcess        = kernel32.NewProc("TerminateProcess")
	procQueryFullProcImageNameW = kernel32.NewProc("QueryFullProcessImageNameW")
	procGetProcessMemoryInfo    = psapi.NewProc("GetProcessMemoryInfo")
	procEnumWindows             = user32.NewProc("EnumWindows")
	procIsWindowVisible         = user32.NewProc("IsWindowVisible")
	procGetWindowTextW          = user32.NewProc("GetWindowTextW")
	procGetWindowTextLengthW    = user32.NewProc("GetWindowTextLengthW")
	procGetWindowThreadProcId   = user32.NewProc("GetWindowThreadProcessId")
	procGetForegroundWindow     = user32.NewProc("GetForegroundWindow")
	procSetForegroundWindow     = user32.NewProc("SetForegroundWindow")
	procShowWindow              = user32.NewProc("ShowWindow")
	procIsIconic                = user32.NewProc("IsIconic")
	procPostMessageW            = user32.NewProc("PostMessageW")
	procAttachThreadInput       = user32.NewProc("AttachThreadInput")
	procGetCurrentThreadId      = kernel32.NewProc("GetCurrentThreadId")
	procOpenClipboard           = user32.NewProc("OpenClipboard")
	procCloseClipboard          = user32.NewProc("CloseClipboard")
	procEmptyClipboard          = user32.NewProc("EmptyClipboard")
	procGetClipboardData        = user32.NewProc("GetClipboardData")
	procSetClipboardData        = user32.NewProc("SetClipboardData")
	procGlobalAlloc             = kernel32.NewProc("GlobalAlloc")
	procGlobalLock              = kernel32.NewProc("GlobalLock")
	procGlobalUnlock            = kernel32.NewProc("GlobalUnlock")
	procGlobalFree              = kernel32.NewProc("GlobalFree")
	procRtlMoveMemory           = kernel32.NewProc("RtlMoveMemory")
	procLstrlenW                = kernel32.NewProc("lstrlenW")
	procLockWorkStation         = user32.NewProc("LockWorkStation")
	procSetSuspendState         = powrprof.NewProc("SetSuspendState")
	procShellExecuteW           = shell32.NewProc("ShellExecuteW")
	procGetLogicalDrives        = kernel32.NewProc("GetLogicalDrives")
)

const (
	processQueryLimitedInfo = 0x1000
	processQueryInfo        = 0x0400
	processVMRead           = 0x0010
	processTerminate        = 0x0001
	swRestore               = 9
	swMinimize              = 6
	swMaximize              = 3
	wmClose                 = 0x0010
	cfUnicodeText           = 13
	gmemMoveable            = 0x0002
)

type fileTime struct {
	Low  uint32
	High uint32
}

func (ft fileTime) uint64() uint64 {
	return uint64(ft.High)<<32 | uint64(ft.Low)
}

type memoryStatusEx struct {
	Length               uint32
	MemoryLoad           uint32
	TotalPhys            uint64
	AvailPhys            uint64
	TotalPageFile        uint64
	AvailPageFile        uint64
	TotalVirtual         uint64
	AvailVirtual         uint64
	AvailExtendedVirtual uint64
}

type systemPowerStatus struct {
	ACLineStatus        byte
	BatteryFlag         byte
	BatteryLifePercent  byte
	SystemStatusFlag    byte
	BatteryLifeTime     uint32
	BatteryFullLifeTime uint32
}

type processMemoryCounters struct {
	Cb                         uint32
	PageFaultCount             uint32
	PeakWorkingSetSize         uintptr
	WorkingSetSize             uintptr
	QuotaPeakPagedPoolUsage    uintptr
	QuotaPagedPoolUsage        uintptr
	QuotaPeakNonPagedPoolUsage uintptr
	QuotaNonPagedPoolUsage     uintptr
	PagefileUsage              uintptr
	PeakPagefileUsage          uintptr
}

type SystemStats struct {
	CPUPercent    float64 `json:"cpu_percent"`
	RAMUsedBytes  uint64  `json:"ram_used_bytes"`
	RAMTotalBytes uint64  `json:"ram_total_bytes"`
	RAMPercent    float64 `json:"ram_percent"`
	DiskFreeBytes uint64  `json:"disk_free_bytes"`
	DiskTotal     uint64  `json:"disk_total_bytes"`
	UptimeSeconds uint64  `json:"uptime_seconds"`
	HasBattery    bool    `json:"has_battery"`
	BatteryPct    int     `json:"battery_percent"`
	Charging      bool    `json:"charging"`
}

type WindowInfo struct {
	HWND       uint64 `json:"hwnd"`
	PID        uint32 `json:"pid"`
	Title      string `json:"title"`
	Process    string `json:"process"`
	Foreground bool   `json:"foreground"`
	Minimized  bool   `json:"minimized"`
}

type ProcessInfo struct {
	PID   uint32  `json:"pid"`
	Name  string  `json:"name"`
	RAMMB float64 `json:"ram_mb"`
}

type cpuSampler struct {
	mu       sync.Mutex
	prevIdle uint64
	prevKern uint64
	prevUser uint64
	lastPct  float64
	hasPrev  bool
}

var globalCPU cpuSampler

func (cs *cpuSampler) Sample() float64 {
	var idle, kern, user fileTime
	r, _, _ := procGetSystemTimes.Call(
		uintptr(unsafe.Pointer(&idle)),
		uintptr(unsafe.Pointer(&kern)),
		uintptr(unsafe.Pointer(&user)),
	)
	if r == 0 {
		return 0
	}
	cs.mu.Lock()
	defer cs.mu.Unlock()
	i, k, u := idle.uint64(), kern.uint64(), user.uint64()
	if !cs.hasPrev {
		cs.prevIdle, cs.prevKern, cs.prevUser = i, k, u
		cs.hasPrev = true
		return cs.lastPct
	}
	di := i - cs.prevIdle
	dk := k - cs.prevKern
	du := u - cs.prevUser
	total := dk + du
	if total > 0 && total >= di {
		cs.lastPct = float64(total-di) * 100.0 / float64(total)
		cs.prevIdle, cs.prevKern, cs.prevUser = i, k, u
	}
	return cs.lastPct
}

func GetSystemStats() SystemStats {
	stats := SystemStats{
		CPUPercent: globalCPU.Sample(),
	}
	var ms memoryStatusEx
	ms.Length = uint32(unsafe.Sizeof(ms))
	if r, _, _ := procGlobalMemoryStatusEx.Call(uintptr(unsafe.Pointer(&ms))); r != 0 {
		stats.RAMTotalBytes = ms.TotalPhys
		if ms.TotalPhys >= ms.AvailPhys {
			stats.RAMUsedBytes = ms.TotalPhys - ms.AvailPhys
		}
		stats.RAMPercent = float64(ms.MemoryLoad)
	}
	root, _ := syscall.UTF16PtrFromString("C:\\")
	var freeAvail, totalBytes, totalFree uint64
	if r, _, _ := procGetDiskFreeSpaceExW.Call(
		uintptr(unsafe.Pointer(root)),
		uintptr(unsafe.Pointer(&freeAvail)),
		uintptr(unsafe.Pointer(&totalBytes)),
		uintptr(unsafe.Pointer(&totalFree)),
	); r != 0 {
		stats.DiskFreeBytes = freeAvail
		stats.DiskTotal = totalBytes
	}
	if up, _, _ := procGetTickCount64.Call(); up > 0 {
		stats.UptimeSeconds = uint64(up) / 1000
	}
	var ps systemPowerStatus
	if r, _, _ := procGetSystemPowerStatus.Call(uintptr(unsafe.Pointer(&ps))); r != 0 {
		if ps.BatteryFlag != 128 && ps.BatteryFlag != 255 && ps.BatteryLifePercent <= 100 {
			stats.HasBattery = true
			stats.BatteryPct = int(ps.BatteryLifePercent)
			stats.Charging = ps.ACLineStatus == 1
		}
	}
	return stats
}

func processNameByPID(pid uint32) string {
	if pid == 0 {
		return "System Idle"
	}
	h, _, _ := procOpenProcess.Call(processQueryLimitedInfo, 0, uintptr(pid))
	if h == 0 {
		return ""
	}
	defer func() { _ = syscall.CloseHandle(syscall.Handle(h)) }()
	var buf [512]uint16
	size := uint32(len(buf))
	r, _, _ := procQueryFullProcImageNameW.Call(h, 0, uintptr(unsafe.Pointer(&buf[0])), uintptr(unsafe.Pointer(&size)))
	if r == 0 || size == 0 {
		return ""
	}
	return filepath.Base(syscall.UTF16ToString(buf[:size]))
}

var (
	winEnumMu   sync.Mutex
	winEnumList []WindowInfo
	winEnumFG   uintptr
	winEnumCB   = syscall.NewCallback(func(hwnd, lParam uintptr) uintptr {
		vis, _, _ := procIsWindowVisible.Call(hwnd)
		if vis == 0 {
			return 1
		}
		titleLen, _, _ := procGetWindowTextLengthW.Call(hwnd)
		if titleLen == 0 {
			return 1
		}
		buf := make([]uint16, titleLen+1)
		got, _, _ := procGetWindowTextW.Call(hwnd, uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))
		if got == 0 {
			return 1
		}
		title := strings.TrimSpace(syscall.UTF16ToString(buf[:got]))
		if title == "" {
			return 1
		}
		var pid uint32
		_, _, _ = procGetWindowThreadProcId.Call(hwnd, uintptr(unsafe.Pointer(&pid)))
		iconic, _, _ := procIsIconic.Call(hwnd)
		winEnumList = append(winEnumList, WindowInfo{
			HWND:       uint64(hwnd),
			PID:        pid,
			Title:      title,
			Process:    processNameByPID(pid),
			Foreground: hwnd == winEnumFG,
			Minimized:  iconic != 0,
		})
		return 1
	})
)

func ListWindows() []WindowInfo {
	winEnumMu.Lock()
	defer winEnumMu.Unlock()
	winEnumList = nil
	winEnumFG, _, _ = procGetForegroundWindow.Call()
	_, _, _ = procEnumWindows.Call(winEnumCB, 0)
	res := make([]WindowInfo, len(winEnumList))
	copy(res, winEnumList)
	return res
}

func ControlWindow(hwndVal uint64, action string) error {
	hwnd := uintptr(hwndVal)
	if hwnd == 0 {
		return errors.New("invalid window handle")
	}
	switch strings.ToLower(action) {
	case "focus":
		iconic, _, _ := procIsIconic.Call(hwnd)
		if iconic != 0 {
			_, _, _ = procShowWindow.Call(hwnd, swRestore)
		}
		fg, _, _ := procGetForegroundWindow.Call()
		var fgThread uintptr
		if fg != 0 {
			fgThread, _, _ = procGetWindowThreadProcId.Call(fg, 0)
		}
		curThread, _, _ := procGetCurrentThreadId.Call()
		if fgThread != 0 && fgThread != curThread {
			_, _, _ = procAttachThreadInput.Call(curThread, fgThread, 1)
			_, _, _ = procSetForegroundWindow.Call(hwnd)
			_, _, _ = procAttachThreadInput.Call(curThread, fgThread, 0)
		} else {
			_, _, _ = procSetForegroundWindow.Call(hwnd)
		}
	case "minimize":
		_, _, _ = procShowWindow.Call(hwnd, swMinimize)
	case "maximize":
		_, _, _ = procShowWindow.Call(hwnd, swMaximize)
	case "restore":
		_, _, _ = procShowWindow.Call(hwnd, swRestore)
	case "close":
		_, _, _ = procPostMessageW.Call(hwnd, wmClose, 0, 0)
	default:
		return errors.New("unknown window action")
	}
	return nil
}

func ListProcesses() ([]ProcessInfo, error) {
	snap, err := syscall.CreateToolhelp32Snapshot(syscall.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return nil, err
	}
	defer func() { _ = syscall.CloseHandle(snap) }()
	var entry syscall.ProcessEntry32
	entry.Size = uint32(unsafe.Sizeof(entry))
	if err := syscall.Process32First(snap, &entry); err != nil {
		return nil, err
	}
	var list []ProcessInfo
	for {
		pid := entry.ProcessID
		name := syscall.UTF16ToString(entry.ExeFile[:])
		var ramMB float64
		if pid > 4 {
			h, _, _ := procOpenProcess.Call(processQueryInfo|processVMRead, 0, uintptr(pid))
			if h != 0 {
				var pmc processMemoryCounters
				pmc.Cb = uint32(unsafe.Sizeof(pmc))
				if r, _, _ := procGetProcessMemoryInfo.Call(h, uintptr(unsafe.Pointer(&pmc)), uintptr(pmc.Cb)); r != 0 {
					ramMB = float64(pmc.WorkingSetSize) / (1024 * 1024)
				}
				_ = syscall.CloseHandle(syscall.Handle(h))
			}
		}
		if pid > 0 {
			list = append(list, ProcessInfo{
				PID:   pid,
				Name:  name,
				RAMMB: ramMB,
			})
		}
		if err := syscall.Process32Next(snap, &entry); err != nil {
			break
		}
	}
	sort.Slice(list, func(i, j int) bool {
		if list[i].RAMMB == list[j].RAMMB {
			return strings.ToLower(list[i].Name) < strings.ToLower(list[j].Name)
		}
		return list[i].RAMMB > list[j].RAMMB
	})
	if len(list) > 120 {
		list = list[:120]
	}
	return list, nil
}

func KillProcess(pid uint32) error {
	if pid <= 4 {
		return errors.New("cannot terminate system process")
	}
	h, _, err := procOpenProcess.Call(processTerminate, 0, uintptr(pid))
	if h == 0 {
		return err
	}
	defer func() { _ = syscall.CloseHandle(syscall.Handle(h)) }()
	r, _, err := procTerminateProcess.Call(h, 1)
	if r == 0 {
		return err
	}
	return nil
}

func openClipboardRetry() bool {
	for i := 0; i < 6; i++ {
		if r, _, _ := procOpenClipboard.Call(0); r != 0 {
			return true
		}
		time.Sleep(15 * time.Millisecond)
	}
	return false
}

func GetClipboardText() (string, error) {
	if !openClipboardRetry() {
		return "", errors.New("clipboard busy")
	}
	defer func() { _, _, _ = procCloseClipboard.Call() }()
	h, _, _ := procGetClipboardData.Call(cfUnicodeText)
	if h == 0 {
		return "", nil
	}
	ptr, _, _ := procGlobalLock.Call(h)
	if ptr == 0 {
		return "", errors.New("GlobalLock failed")
	}
	defer func() { _, _, _ = procGlobalUnlock.Call(h) }()
	nRaw, _, _ := procLstrlenW.Call(ptr)
	n := int(nRaw)
	if n <= 0 {
		return "", nil
	}
	if n > (1 << 18) {
		n = 1 << 18
	}
	buf := make([]uint16, n)
	_, _, _ = procRtlMoveMemory.Call(uintptr(unsafe.Pointer(&buf[0])), ptr, uintptr(n*2))
	return syscall.UTF16ToString(buf), nil
}

func SetClipboardText(text string) error {
	if !openClipboardRetry() {
		return errors.New("clipboard busy")
	}
	defer func() { _, _, _ = procCloseClipboard.Call() }()
	if r, _, _ := procEmptyClipboard.Call(); r == 0 {
		return errors.New("EmptyClipboard failed")
	}
	encoded := utf16.Encode([]rune(text))
	encoded = append(encoded, 0)
	byteSize := uintptr(len(encoded) * 2)
	hMem, _, _ := procGlobalAlloc.Call(gmemMoveable, byteSize)
	if hMem == 0 {
		return errors.New("GlobalAlloc failed")
	}
	ptr, _, _ := procGlobalLock.Call(hMem)
	if ptr == 0 {
		_, _, _ = procGlobalFree.Call(hMem)
		return errors.New("GlobalLock failed")
	}
	_, _, _ = procRtlMoveMemory.Call(ptr, uintptr(unsafe.Pointer(&encoded[0])), byteSize)
	_, _, _ = procGlobalUnlock.Call(hMem)
	if r, _, _ := procSetClipboardData.Call(cfUnicodeText, hMem); r == 0 {
		_, _, _ = procGlobalFree.Call(hMem)
		return errors.New("SetClipboardData failed")
	}
	return nil
}

func OpenURLOnPC(raw string) error {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return errors.New("empty url")
	}
	if !strings.Contains(trimmed, "://") {
		trimmed = "https://" + trimmed
	}
	u, err := url.Parse(trimmed)
	if err != nil {
		return err
	}
	scheme := strings.ToLower(u.Scheme)
	if scheme != "http" && scheme != "https" {
		return errors.New("only http and https urls are allowed")
	}
	verb, _ := syscall.UTF16PtrFromString("open")
	target, err := syscall.UTF16PtrFromString(u.String())
	if err != nil {
		return err
	}
	r, _, _ := procShellExecuteW.Call(0, uintptr(unsafe.Pointer(verb)), uintptr(unsafe.Pointer(target)), 0, 0, 1)
	if r <= 32 {
		return errors.New("ShellExecute failed")
	}
	return nil
}

func OpenPathOnPC(targetPath string) error {
	clean := strings.TrimSpace(targetPath)
	if clean == "" {
		return errors.New("empty path")
	}
	verb, _ := syscall.UTF16PtrFromString("open")
	target, err := syscall.UTF16PtrFromString(clean)
	if err != nil {
		return err
	}
	r, _, _ := procShellExecuteW.Call(0, uintptr(unsafe.Pointer(verb)), uintptr(unsafe.Pointer(target)), 0, 0, 1)
	if r <= 32 {
		return errors.New("ShellExecute failed")
	}
	return nil
}

func RunShellCommand(command string) error {
	cmdStr := strings.TrimSpace(command)
	if cmdStr == "" {
		return errors.New("empty command")
	}
	cmd := exec.Command("cmd.exe", "/C", cmdStr)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	return cmd.Start()
}

func PowerAction(action string) error {
	switch strings.ToLower(action) {
	case "lock":
		r, _, _ := procLockWorkStation.Call()
		if r == 0 {
			return errors.New("LockWorkStation failed")
		}
		return nil
	case "sleep":
		go func() {
			time.Sleep(400 * time.Millisecond)
			_, _, _ = procSetSuspendState.Call(0, 0, 0)
		}()
		return nil
	case "restart", "reboot":
		go func() {
			time.Sleep(400 * time.Millisecond)
			_ = exec.Command("shutdown", "/r", "/t", "0").Run()
		}()
		return nil
	case "shutdown", "poweroff":
		go func() {
			time.Sleep(400 * time.Millisecond)
			_ = exec.Command("shutdown", "/s", "/t", "0").Run()
		}()
		return nil
	default:
		return errors.New("unknown power action")
	}
}

func ListDrives() []string {
	mask, _, _ := procGetLogicalDrives.Call()
	var drives []string
	for i := 0; i < 26; i++ {
		if (mask & (1 << uint(i))) != 0 {
			drives = append(drives, string(rune('A'+i))+":\\")
		}
	}
	return drives
}
