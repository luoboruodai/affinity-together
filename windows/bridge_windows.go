package main

import (
	"bufio"
	"encoding/json"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"time"
	"unsafe"
)

type coreBridge struct {
	cmd      *exec.Cmd
	input    io.WriteCloser
	commands chan map[string]any
	stopCh   chan struct{}
	stopped  bool
	done     chan struct{}
	queue    *parityAuditBridgeQueue
	window   uintptr
}

const createNoWindow = 0x08000000

func (b *coreBridge) notify(m map[string]any) {
	if b.queue != nil && b.queue.push(m) && b.window != 0 {
		postWnd.Call(b.window, 0x8001, 0, 0)
	}
}
func (b *coreBridge) drain() []map[string]any {
	if b.queue == nil {
		return nil
	}
	return b.queue.drain()
}

var (
	advapi32            = syscall.NewLazyDLL("advapi32.dll")
	procRegOpenKeyExW   = advapi32.NewProc("RegOpenKeyExW")
	procRegQueryValueEx = advapi32.NewProc("RegQueryValueExW")
	procRegCloseKey     = advapi32.NewProc("RegCloseKey")
)

const (
	hkeyCurrentUser = 0x80000001
	keyRead         = 0x20019
)

func regQueryRaw(root uintptr, subkey, name string) ([]byte, uint32, bool) {
	subKeyPtr, err := syscall.UTF16PtrFromString(subkey)
	if err != nil {
		return nil, 0, false
	}
	var keyHandle uintptr
	r, _, _ := procRegOpenKeyExW.Call(root, uintptr(unsafe.Pointer(subKeyPtr)), 0, keyRead, uintptr(unsafe.Pointer(&keyHandle)))
	if r != 0 {
		return nil, 0, false
	}
	defer procRegCloseKey.Call(keyHandle)
	namePtr, err := syscall.UTF16PtrFromString(name)
	if err != nil {
		return nil, 0, false
	}
	var dataType uint32
	size := uint32(1024)
	buf := make([]byte, size)
	r, _, _ = procRegQueryValueEx.Call(keyHandle, uintptr(unsafe.Pointer(namePtr)), 0, uintptr(unsafe.Pointer(&dataType)), uintptr(unsafe.Pointer(&buf[0])), uintptr(unsafe.Pointer(&size)))
	if r == 234 && size > 1024 && size <= 65536 { // ERROR_MORE_DATA
		buf = make([]byte, size)
		r, _, _ = procRegQueryValueEx.Call(keyHandle, uintptr(unsafe.Pointer(namePtr)), 0, uintptr(unsafe.Pointer(&dataType)), uintptr(unsafe.Pointer(&buf[0])), uintptr(unsafe.Pointer(&size)))
	}
	if r != 0 || size == 0 || size > uint32(len(buf)) {
		return nil, 0, false
	}
	return buf[:size], dataType, true
}

func regReadString(root uintptr, subkey, name string) string {
	b, dt, ok := regQueryRaw(root, subkey, name)
	if !ok || (dt != 1 && dt != 2) || len(b) < 2 { // REG_SZ or REG_EXPAND_SZ
		return ""
	}
	n := len(b) / 2
	u16 := unsafe.Slice((*uint16)(unsafe.Pointer(&b[0])), n)
	return syscall.UTF16ToString(u16)
}

func regReadDWORD(root uintptr, subkey, name string) uint32 {
	b, dt, ok := regQueryRaw(root, subkey, name)
	if !ok || dt != 4 || len(b) < 4 { // REG_DWORD
		return 0
	}
	return uint32(b[0]) | uint32(b[1])<<8 | uint32(b[2])<<16 | uint32(b[3])<<24
}

// readSystemProxy reads Windows IE/WinINet per-user proxy settings (HKCU Internet Settings).
func readSystemProxy() proxySettings {
	const sub = "Software\\Microsoft\\Windows\\CurrentVersion\\Internet Settings"
	enabled := regReadDWORD(hkeyCurrentUser, sub, "ProxyEnable") == 1
	server := regReadString(hkeyCurrentUser, sub, "ProxyServer")
	overrides := regReadString(hkeyCurrentUser, sub, "ProxyOverride")
	return proxySettings{enabled: enabled, server: server, overrides: overrides}
}

func (b *coreBridge) start() error {
	file, e := os.Executable()
	if e != nil {
		return e
	}
	dir := filepath.Dir(file)
	b.cmd = exec.Command(filepath.Join(dir, "runtime", "node.exe"), filepath.Join(dir, "resources", "core", "main.mjs"))
	b.cmd.Dir = filepath.Join(dir, "resources")
	// HideWindow hides STARTUPINFO window; CREATE_NO_WINDOW additionally prevents
	// a console host window from flashing when bundled node.exe is spawned.
	b.cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: createNoWindow}
	b.cmd.Env = buildProxyEnv(os.Environ(), readSystemProxy())
	b.input, e = b.cmd.StdinPipe()
	if e != nil {
		return e
	}
	out, e := b.cmd.StdoutPipe()
	if e != nil {
		return e
	}
	if e = b.cmd.Start(); e != nil {
		return e
	}
	b.commands = make(chan map[string]any, 128)
	b.stopCh = make(chan struct{})
	b.done = make(chan struct{})
	b.queue = &parityAuditBridgeQueue{}
	b.stopped = false
	go func() {
		writer := json.NewEncoder(b.input)
		for {
			msg, ok := parityAuditNextCommand(b.commands, b.stopCh)
			if !ok {
				break
			}
			if err := writer.Encode(msg); err != nil {
				break
			}
		}
		b.input.Close()
	}()
	go func() {
		sc := bufio.NewReader(out)
		for {
			line, err := sc.ReadBytes('\n')
			if len(line) > 0 {
				var m map[string]any
				if json.Unmarshal(line, &m) == nil {
					b.notify(m)
				}
			}
			if err != nil {
				break
			}
		}
		b.cmd.Wait()
		close(b.done)
		b.notify(map[string]any{"type": "stopped"})
	}()
	return nil
}
func (b *coreBridge) send(m map[string]any) {
	if b.commands == nil || b.stopCh == nil {
		return
	}
	// Never close b.commands: concurrent senders must never hit send-on-closed
	// panic. Stopping closes stopCh, so blocked/future senders return promptly.
	if !parityAuditCanSend(b.done, b.stopCh) {
		return
	}
	select {
	case <-b.done:
	case <-b.stopCh:
	case b.commands <- m:
	}
}

// sendBestEffort queues a command only if there is room right now (never blocks).
func (b *coreBridge) sendBestEffort(m map[string]any) bool {
	if b.commands == nil || b.stopCh == nil || !parityAuditCanSend(b.done, b.stopCh) {
		return false
	}
	select {
	case <-b.done:
		return false
	case <-b.stopCh:
		return false
	case b.commands <- m:
		return true
	default:
		return false
	}
}
func (b *coreBridge) stop() { b.stopWithGrace(1500 * time.Millisecond) }

func (b *coreBridge) stopWithGrace(grace time.Duration) {
	if b.commands == nil || b.stopCh == nil || b.cmd == nil || b.cmd.Process == nil || b.stopped {
		return
	}
	// stop is only called from the main thread after the message loop exits.
	b.stopped = true
	select {
	case <-b.stopCh:
	default:
		close(b.stopCh)
	}
	// EOF on stdin triggers core readline close -> graceful session.close.
	_ = b.input.Close()
	if grace <= 0 {
		grace = time.Millisecond
	}
	select {
	case <-b.done:
	case <-time.After(grace):
		_ = b.cmd.Process.Kill()
		<-b.done
	}
}
