package main

import (
	"bufio"
	"encoding/json"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"syscall"
	"time"
)

type coreBridge struct {
	cmd      *exec.Cmd
	input    io.WriteCloser
	commands chan map[string]any
	done     chan struct{}
	lock     sync.Mutex
	queue    []map[string]any
	window   uintptr
}

func (b *coreBridge) notify(m map[string]any) {
	b.lock.Lock()
	b.queue = append(b.queue, m)
	first := len(b.queue) == 1
	b.lock.Unlock()
	if first {
		postWnd.Call(b.window, 0x8001, 0, 0)
	}
}
func (b *coreBridge) drain() []map[string]any {
	b.lock.Lock()
	defer b.lock.Unlock()
	q := b.queue
	b.queue = nil
	return q
}
func (b *coreBridge) start() error {
	file, e := os.Executable()
	if e != nil {
		return e
	}
	dir := filepath.Dir(file)
	b.cmd = exec.Command(filepath.Join(dir, "runtime", "node.exe"), filepath.Join(dir, "resources", "core", "main.mjs"))
	b.cmd.Dir = filepath.Join(dir, "resources")
	b.cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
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
	b.done = make(chan struct{})
	go func() {
		writer := json.NewEncoder(b.input)
		for msg := range b.commands {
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
	if b.commands == nil {
		return
	}
	select {
	case <-b.done:
		return
	case b.commands <- m:
	}
}
func (b *coreBridge) stop() {
	if b.commands == nil {
		return
	}
	close(b.commands)
	select {
	case <-b.done:
	case <-time.After(7 * time.Second):
		_ = b.cmd.Process.Kill()
		<-b.done
	}
	b.commands = nil
}
