//go:build windows

// A CI probe for the installed executable's actual Win32 controls.
package main

import (
	"encoding/binary"
	"encoding/json"
	"fmt"
	"os"
	"runtime"
	"strconv"
	"syscall"
	"time"
	"unsafe"
)

var u = syscall.NewLazyDLL("user32.dll")
var g = syscall.NewLazyDLL("gdi32.dll")

func proc(name string) *syscall.LazyProc { return u.NewProc(name) }

var stringsInUse [][]uint16

func ptr(s string) uintptr {
	text, err := syscall.UTF16FromString(s)
	if err != nil {
		panic(err)
	}
	stringsInUse = append(stringsInUse, text)
	return uintptr(unsafe.Pointer(&text[0]))
}

// This probe passes addresses through LazyProc.Call wrappers. Retaining typed
// pointers makes each native output heap-backed and live until the probe exits.
var nativeArguments []any

func address[T any](v *T) uintptr {
	nativeArguments = append(nativeArguments, v)
	return uintptr(unsafe.Pointer(v))
}
func number(s string) uintptr { n, _ := strconv.ParseUint(s, 10, 64); return uintptr(n) }

type point struct{ X, Y int32 }
type rect struct{ L, T, R, B int32 }

var windowTextBuffer [8192]uint16

func text(h uintptr) string {
	buf := windowTextBuffer[:]
	buf[0] = 0
	proc("SendMessageW").Call(h, 13, uintptr(len(buf)), address(&buf[0]))
	return syscall.UTF16ToString(buf)
}
func window(pid uint32) uintptr {
	var found uintptr
	cb := syscall.NewCallback(func(h, l uintptr) uintptr {
		var id uint32
		proc("GetWindowThreadProcessId").Call(h, address(&id))
		name := make([]uint16, 128)
		proc("GetClassNameW").Call(h, address(&name[0]), uintptr(len(name)))
		if id == pid && (syscall.UTF16ToString(name) == "AffinityTogetherPanel" || syscall.UTF16ToString(name) == "TogetherCIMockAffinity") {
			found = h
			return 0
		}
		return 1
	})
	proc("EnumWindows").Call(cb, 0)
	return found
}
func send(h uintptr, msg uint32, w, l uintptr) uintptr {
	v, _, _ := proc("SendMessageW").Call(h, uintptr(msg), w, l)
	return v
}
func screenshot(h uintptr, dest string, desktop bool) error {
	mode := "window"
	if desktop {
		mode = "desktop"
	}
	return capturePixels(h, dest, mode)
}

// Desktop fallback is restricted to the foreground panel's own client bounds.
// Hidden or covered windows produce explicit gaps rather than unrelated pixels.
func panelFrame(h uintptr, dest string) (string, error) {
	visible, _, _ := proc("IsWindowVisible").Call(h)
	if visible == 0 {
		return "", fmt.Errorf("panel hidden")
	}
	if err := capturePixels(h, dest, "window"); err == nil {
		return "PrintWindow", nil
	}
	foreground, _, _ := proc("GetForegroundWindow").Call()
	if foreground != h {
		return "", fmt.Errorf("window capture unavailable and panel not foreground")
	}
	if err := capturePixels(h, dest, "client-desktop"); err != nil {
		return "", err
	}
	return "desktop-client-fallback", nil
}
func capturePixels(h uintptr, dest string, mode string) error {
	var r rect
	proc("GetClientRect").Call(h, address(&r))
	w, hg := r.R, r.B
	if mode == "desktop" {
		proc("GetWindowRect").Call(h, address(&r))
		w, hg = r.R-r.L, r.B-r.T
	}
	if w < 2 || hg < 2 {
		return fmt.Errorf("empty window")
	}
	dc, _, _ := g.NewProc("CreateCompatibleDC").Call(0)
	info := struct {
		Size               uint32
		W, H               int32
		Planes, Bits       uint16
		Compression, Bytes uint32
		X, Y               int32
		Used, Important    uint32
	}{Size: 40, W: w, H: hg, Planes: 1, Bits: 32}
	var pixels unsafe.Pointer
	bitmap, _, _ := g.NewProc("CreateDIBSection").Call(dc, address(&info), 0, address(&pixels), 0, 0)
	if bitmap == 0 || pixels == nil {
		return fmt.Errorf("DIB unavailable")
	}
	old, _, _ := g.NewProc("SelectObject").Call(dc, bitmap)
	defer func() {
		g.NewProc("SelectObject").Call(dc, old)
		g.NewProc("DeleteObject").Call(bitmap)
		g.NewProc("DeleteDC").Call(dc)
	}()
	if mode != "window" {
		if mode == "client-desktop" {
			origin := point{}
			proc("ClientToScreen").Call(h, address(&origin))
			r.L, r.T = origin.X, origin.Y
		}
		source, _, _ := proc("GetDC").Call(0)
		g.NewProc("BitBlt").Call(dc, 0, 0, uintptr(w), uintptr(hg), source, uintptr(r.L), uintptr(r.T), 0x40cc0020)
		proc("ReleaseDC").Call(0, source)
	} else {
		proc("PrintWindow").Call(h, dc, 3)
	}
	g.NewProc("GdiFlush").Call()
	bytes := make([]byte, int(w*hg*4))
	copy(bytes, unsafe.Slice((*byte)(pixels), len(bytes)))
	varied := false
	for i := 4; i < len(bytes); i += 4 {
		if bytes[i] != bytes[0] || bytes[i+1] != bytes[1] || bytes[i+2] != bytes[2] {
			varied = true
			break
		}
	}
	if !varied {
		return fmt.Errorf("%s returned uniform pixels", mode)
	}
	header := make([]byte, 54)
	header[0] = 'B'
	header[1] = 'M'
	binary.LittleEndian.PutUint32(header[2:], uint32(len(bytes)+54))
	binary.LittleEndian.PutUint32(header[10:], 54)
	binary.LittleEndian.PutUint32(header[14:], 40)
	binary.LittleEndian.PutUint32(header[18:], uint32(w))
	binary.LittleEndian.PutUint32(header[22:], uint32(hg))
	binary.LittleEndian.PutUint16(header[26:], 1)
	binary.LittleEndian.PutUint16(header[28:], 32)
	return os.WriteFile(dest, append(header, bytes...), 0644)
}
func main() {
	runtime.LockOSThread()
	proc("SetProcessDPIAware").Call()
	if len(os.Args) < 3 {
		os.Exit(2)
	}
	op := os.Args[1]
	if op == "host" {
		runHost(os.Args[2])
		return
	}
	pid := uint32(number(os.Args[2]))
	h := window(pid)
	if h == 0 {
		os.Exit(4)
	}
	if op == "windows" {
		result := []map[string]any{}
		proc("EnumWindows").Call(syscall.NewCallback(func(other, l uintptr) uintptr {
			var owner uint32
			proc("GetWindowThreadProcessId").Call(other, address(&owner))
			if owner != pid {
				return 1
			}
			name := make([]uint16, 128)
			proc("GetClassNameW").Call(other, address(&name[0]), uintptr(len(name)))
			visible, _, _ := proc("IsWindowVisible").Call(other)
			var area rect
			proc("GetWindowRect").Call(other, address(&area))
			result = append(result, map[string]any{"class": syscall.UTF16ToString(name), "title": text(other), "visible": visible != 0, "rect": area})
			return 1
		}), 0)
		json.NewEncoder(os.Stdout).Encode(result)
		return
	}
	if op == "dump" {
		rows := []map[string]any{}
		for id := 100; id <= 147; id++ {
			child, _, _ := proc("GetDlgItem").Call(h, uintptr(id))
			if child == 0 {
				continue
			}
			visible, _, _ := proc("IsWindowVisible").Call(child)
			enabled, _, _ := proc("IsWindowEnabled").Call(child)
			var r rect
			proc("GetWindowRect").Call(child, address(&r))
			rows = append(rows, map[string]any{"id": id, "visible": visible != 0, "enabled": enabled != 0, "text": text(child), "rect": r})
		}
		json.NewEncoder(os.Stdout).Encode(rows)
		return
	}
	if op == "capture" || op == "desktop" {
		if e := screenshot(h, os.Args[3], op == "desktop"); e != nil {
			fmt.Fprintln(os.Stderr, e)
			os.Exit(5)
		}
		return
	}
	if op == "record" || op == "record-desktop" {
		dir := os.Args[3]
		os.MkdirAll(dir, 0755)
		start := time.Now()
		count, attempts, gaps := 0, 0, 0
		sources := map[string]int{}
		file, _ := os.Create(dir + "/frames.jsonl")
		gapFile, _ := os.Create(dir + "/gaps.jsonl")
		defer file.Close()
		defer gapFile.Close()
		for attempts < 1600 {
			if _, err := os.Stat(dir + "/stop"); err == nil {
				break
			}
			dest := fmt.Sprintf("%s/%05d.bmp", dir, count)
			source := "desktop-window-bounds"
			var err error
			if op == "record-desktop" {
				err = screenshot(h, dest, true)
			} else {
				source, err = panelFrame(h, dest)
			}
			elapsed := time.Since(start).Seconds()
			if err != nil {
				gaps++
				json.NewEncoder(gapFile).Encode(map[string]any{"attempt": attempts, "seconds": elapsed, "reason": err.Error()})
			} else {
				json.NewEncoder(file).Encode(map[string]any{"frame": count, "seconds": elapsed, "source": source})
				sources[source]++
				count++
			}
			attempts++
			time.Sleep(time.Until(start.Add(time.Duration(attempts) * 125 * time.Millisecond)))
		}
		summary, _ := json.MarshalIndent(map[string]any{"frames": count, "attempts": attempts, "gaps": gaps, "seconds": time.Since(start).Seconds(), "sources": sources, "mode": op}, "", "  ")
		os.WriteFile(dir+"/capture-summary.json", summary, 0644)
		fmt.Printf("frames %d gaps %d\n", count, gaps)
		if count == 0 {
			os.Exit(5)
		}
		return
	}
	if op == "overlays" {
		rows := []map[string]any{}
		cb := syscall.NewCallback(func(other, unused uintptr) uintptr {
			var owner uint32
			proc("GetWindowThreadProcessId").Call(other, address(&owner))
			name := make([]uint16, 128)
			proc("GetClassNameW").Call(other, address(&name[0]), uintptr(len(name)))
			if owner == pid && syscall.UTF16ToString(name) == "TogetherCanvasOverlay" {
				var area rect
				proc("GetWindowRect").Call(other, address(&area))
				visible, _, _ := proc("IsWindowVisible").Call(other)
				rows = append(rows, map[string]any{"title": text(other), "rect": area, "visible": visible != 0})
			}
			return 1
		})
		proc("EnumWindows").Call(cb, 0)
		json.NewEncoder(os.Stdout).Encode(rows)
		return
	}
	if op == "hover" {
		x, y := int32(number(os.Args[3])), int32(number(os.Args[4]))
		var area rect
		proc("GetWindowRect").Call(h, address(&area))
		if x < area.L || x >= area.R || y < area.T || y >= area.B {
			os.Exit(9)
		}
		proc("SetCursorPos").Call(uintptr(x), uintptr(y))
		return
	}
	if op == "paper" {
		p := point{40, 90}
		proc("ClientToScreen").Call(h, address(&p))
		json.NewEncoder(os.Stdout).Encode(rect{p.X, p.Y, p.X + 640, p.Y + 480})
		return
	}
	if op == "focus" {
		proc("SetForegroundWindow").Call(h)
		return
	}
	if op == "hide" {
		proc("ShowWindow").Call(h, 0)
		return
	}
	if op == "show" {
		proc("ShowWindow").Call(h, 8)
		return
	}
	if op == "mouse" {
		var area rect
		proc("GetWindowRect").Call(h, address(&area))
		x, y := int32(number(os.Args[3])), int32(number(os.Args[4]))
		if x < area.L || x >= area.R || y < area.T || y >= area.B {
			os.Exit(9)
		}
		proc("SetForegroundWindow").Call(h)
		proc("SetCursorPos").Call(uintptr(x), uintptr(y))
		proc("mouse_event").Call(2, 0, 0, 0, 0)
		time.Sleep(110 * time.Millisecond)
		proc("mouse_event").Call(4, 0, 0, 0, 0)
		time.Sleep(110 * time.Millisecond)
		return
	}
	if op == "copy" {
		opened, _, _ := proc("OpenClipboard").Call(h)
		if opened == 0 {
			os.Exit(8)
		}
		defer proc("CloseClipboard").Call()
		data, _, _ := proc("GetClipboardData").Call(13)
		k := syscall.NewLazyDLL("kernel32.dll")
		size, _, _ := k.NewProc("GlobalSize").Call(data)
		memory, _, _ := k.NewProc("GlobalLock").Call(data)
		if memory == 0 || size < 2 {
			os.Exit(8)
		}
		defer k.NewProc("GlobalUnlock").Call(data)
		fmt.Print(syscall.UTF16ToString(unsafe.Slice((*uint16)(unsafe.Pointer(memory)), int(size/2))))
		return
	}
	if op == "close" {
		proc("PostMessageW").Call(h, 16, 0, 0)
		return
	}
	if len(os.Args) < 4 {
		os.Exit(2)
	}
	id := number(os.Args[3])
	child, _, _ := proc("GetDlgItem").Call(h, id)
	if child == 0 {
		os.Exit(6)
	}
	switch op {
	case "menu":
		if id != 126 || len(os.Args) < 5 {
			os.Exit(2)
		}
		proc("SetForegroundWindow").Call(h)
		var button rect
		proc("GetWindowRect").Call(child, address(&button))
		proc("SetCursorPos").Call(uintptr((button.L+button.R)/2), uintptr((button.T+button.B)/2))
		proc("mouse_event").Call(2, 0, 0, 0, 0)
		time.Sleep(45 * time.Millisecond)
		proc("mouse_event").Call(4, 0, 0, 0, 0)
		opened := false
		var popup uintptr
		for deadline := time.Now().Add(2 * time.Second); time.Now().Before(deadline); {
			proc("EnumWindows").Call(syscall.NewCallback(func(other, l uintptr) uintptr {
				var owner uint32
				proc("GetWindowThreadProcessId").Call(other, address(&owner))
				name := make([]uint16, 64)
				proc("GetClassNameW").Call(other, address(&name[0]), uintptr(len(name)))
				if owner == pid && syscall.UTF16ToString(name) == "#32768" {
					visible, _, _ := proc("IsWindowVisible").Call(other)
					if visible == 0 {
						return 1
					}
					popup = other
					opened = true
					return 0
				}
				return 1
			}), 0)
			if opened {
				break
			}
			time.Sleep(40 * time.Millisecond)
		}
		if !opened {
			fmt.Fprintln(os.Stderr, "The visible room menu did not open after its actual pointer click")
			os.Exit(12)
		}
		info := struct {
			Size         uint32
			Bar          rect
			Pad          uint32
			Menu, Window uintptr
			Flags, Tail  uint32
		}{}
		info.Size = uint32(unsafe.Sizeof(info))
		ok, _, err := proc("GetMenuBarInfo").Call(popup, uintptr(0xfffffffffffffffc), 0, address(&info))
		if ok == 0 || info.Menu == 0 {
			fmt.Fprintln(os.Stderr, "Popup menu information unavailable", err)
			os.Exit(13)
		}
		wanted := map[string]uintptr{"align": 112, "leave": 119, "quit": 900}[os.Args[4]]
		count, _, _ := proc("GetMenuItemCount").Call(info.Menu)
		chosen := -1
		for i := 0; i < int(count); i++ {
			item, _, _ := proc("GetMenuItemID").Call(info.Menu, uintptr(i))
			if item == wanted {
				chosen = i
				break
			}
		}
		if chosen < 0 {
			fmt.Fprintln(os.Stderr, "Requested command absent from actual menu", wanted)
			os.Exit(14)
		}
		var itemBox rect
		ok, _, err = proc("GetMenuItemRect").Call(0, info.Menu, uintptr(chosen), address(&itemBox))
		if ok == 0 || itemBox.R <= itemBox.L || itemBox.B <= itemBox.T {
			fmt.Fprintln(os.Stderr, "Actual menu item geometry unavailable", err)
			os.Exit(15)
		}
		labelBuffer := make([]uint16, 256)
		proc("GetMenuStringW").Call(info.Menu, uintptr(chosen), address(&labelBuffer[0]), uintptr(len(labelBuffer)), 0x400)
		label := syscall.UTF16ToString(labelBuffer)
		proc("SetCursorPos").Call(uintptr((itemBox.L+itemBox.R)/2), uintptr((itemBox.T+itemBox.B)/2))
		proc("mouse_event").Call(2, 0, 0, 0, 0)
		time.Sleep(60 * time.Millisecond)
		proc("mouse_event").Call(4, 0, 0, 0, 0)
		time.Sleep(180 * time.Millisecond)
		json.NewEncoder(os.Stdout).Encode(map[string]any{"command": wanted, "position": chosen, "label": label, "rect": itemBox})
	case "pixel":
		if len(os.Args) < 6 {
			os.Exit(2)
		}
		var box rect
		proc("GetWindowRect").Call(child, address(&box))
		x, y := int32(number(os.Args[4])), int32(number(os.Args[5]))
		if x < 0 || y < 0 || x >= box.R-box.L || y >= box.B-box.T {
			os.Exit(9)
		}
		dc, _, _ := proc("GetDC").Call(0)
		color, _, _ := g.NewProc("GetPixel").Call(dc, uintptr(box.L+x), uintptr(box.T+y))
		proc("ReleaseDC").Call(0, dc)
		json.NewEncoder(os.Stdout).Encode(map[string]uint32{"r": uint32(color) & 255, "g": uint32(color>>8) & 255, "b": uint32(color>>16) & 255})
	case "set":
		b, e := os.ReadFile(os.Args[4])
		if e != nil {
			panic(e)
		}
		result, _, lastError := proc("SendMessageW").Call(child, 12, 0, ptr(string(b)))
		json.NewEncoder(os.Stdout).Encode(map[string]any{"setResult": result, "lastError": lastError.Error()})
		if result == 0 {
			os.Exit(11)
		}
	case "click":
		enabled, _, _ := proc("IsWindowEnabled").Call(child)
		if enabled == 0 {
			os.Exit(7)
		}
		send(child, 0xf5, 0, 0)
	case "get":
		fmt.Print(text(child))
	case "probe":
		length := send(child, 14, 0, 0)
		windowTextBuffer[0] = 0
		count, _, lastError := proc("SendMessageW").Call(child, 13, uintptr(len(windowTextBuffer)), address(&windowTextBuffer[0]))
		json.NewEncoder(os.Stdout).Encode(map[string]any{"length": length, "count": count, "lastError": lastError.Error()})
	case "list":
		items := []string{}
		n := int(send(child, 0x18b, 0, 0))
		for i := 0; i < n; i++ {
			buf := make([]uint16, 4096)
			send(child, 0x189, uintptr(i), address(&buf[0]))
			items = append(items, syscall.UTF16ToString(buf))
		}
		json.NewEncoder(os.Stdout).Encode(items)
	case "select":
		index := number(os.Args[4])
		send(child, 0x186, index, 0)
		send(h, 0x111, id|2<<16, child)
	default:
		os.Exit(2)
	}
}

// The fixture is a separate executable named Affinity.exe in the CI directory.
// Its title and screenshots explicitly identify the synthetic SDK document.
var hostFile string
var hostWindow uintptr
var hostCallback = syscall.NewCallback(func(h uintptr, msg uint32, w, l uintptr) uintptr {
	switch msg {
	case 0xf:
		ps := struct {
			DC              uintptr
			Erase           int32
			Box             rect
			Restore, Update int32
			Reserved        [32]byte
		}{}
		dc, _, _ := proc("BeginPaint").Call(h, address(&ps))
		var r rect
		proc("GetClientRect").Call(h, address(&r))
		paintRect(dc, r, 0x00eeeeee)
		paper := rect{40, 90, 680, 570}
		paintRect(dc, paper, 0x00ffffff)
		g.NewProc("SetBkMode").Call(dc, 1)
		g.NewProc("SetTextColor").Call(dc, 0x00202020)
		title := rect{20, 12, 760, 70}
		proc("DrawTextW").Call(dc, ptr("SYNTHETIC AFFINITY MCP FIXTURE - CI\nReal Affinity is not installed on this runner"), ^uintptr(0), address(&title), 0x10)
		data, _ := os.ReadFile(hostFile)
		var model struct {
			Layers []struct {
				X, Y, Width, Height float64
				Visible             bool
			}
			Selected []string
		}
		json.Unmarshal(data, &model)
		for i, row := range model.Layers {
			if !row.Visible {
				continue
			}
			x, y := int32(row.X*2)+40, int32(row.Y*2)+90
			box := rect{x, y, x + int32(row.Width*2), y + int32(row.Height*2)}
			color := uintptr(0x0069772c)
			if i == 1 {
				color = 0x006d7760
			}
			paintRect(dc, box, color)
		}
		proc("EndPaint").Call(h, address(&ps))
		return 0
	case 0x113:
		proc("InvalidateRect").Call(h, 0, 0)
		return 0
	case 0x10:
		proc("DestroyWindow").Call(h)
		return 0
	case 2:
		proc("PostQuitMessage").Call(0)
		return 0
	}
	v, _, _ := proc("DefWindowProcW").Call(h, uintptr(msg), w, l)
	return v
})

func paintRect(dc uintptr, r rect, color uintptr) {
	brush, _, _ := g.NewProc("CreateSolidBrush").Call(color)
	proc("FillRect").Call(dc, address(&r), brush)
	g.NewProc("DeleteObject").Call(brush)
}
func runHost(file string) {
	hostFile = file
	module, _, _ := syscall.NewLazyDLL("kernel32.dll").NewProc("GetModuleHandleW").Call(0)
	wc := struct {
		Size, Style                        uint32
		Proc                               uintptr
		ClassExtra, WindowExtra            int32
		Instance, Icon, Cursor, Background uintptr
		Menu, Name                         *uint16
		SmallIcon                          uintptr
	}{Proc: hostCallback, Instance: module}
	name, _ := syscall.UTF16PtrFromString("TogetherCIMockAffinity")
	wc.Name = name
	wc.Size = uint32(unsafe.Sizeof(wc))
	proc("RegisterClassExW").Call(address(&wc))
	hostWindow, _, _ = proc("CreateWindowExW").Call(0, address(name), ptr("Synthetic Affinity MCP fixture - CI"), 0x10cf0000, 10, 35, 800, 660, 0, 0, module, 0)
	proc("ShowWindow").Call(hostWindow, 5)
	proc("SetTimer").Call(hostWindow, 1, 100, 0)
	message := struct {
		H       uintptr
		ID      uint32
		W, L    uintptr
		Time    uint32
		Point   point
		Private uint32
	}{}
	for {
		r, _, _ := proc("GetMessageW").Call(address(&message), 0, 0, 0)
		if int32(r) <= 0 {
			break
		}
		proc("TranslateMessage").Call(address(&message))
		proc("DispatchMessageW").Call(address(&message))
	}
}
