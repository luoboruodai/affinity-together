package main

import (
	"os"
	"sync"
	"syscall"
	"unsafe"
)

var msimg32 = syscall.NewLazyDLL("msimg32.dll")
var procAlphaBlend = msimg32.NewProc("AlphaBlend")

const kubaiIconMaxPNGBytes int64 = 1 << 20 // 48x48 PNGs are a few KB; cap file reads at 1 MiB.

type kubaiIconBitmap struct {
	dc, bmp       uintptr
	width, height int32
	ready, loaded bool
}

// invalidKubaiIconBitmap is shared and never inserted into kubaiIconCache.items,
// so non-whitelisted names/tints cannot grow the process cache unboundedly.
var invalidKubaiIconBitmap = &kubaiIconBitmap{}

var kubaiIconCache = struct {
	sync.Mutex
	items   map[string]*kubaiIconBitmap
	exePath string
	exeDone bool
}{items: map[string]*kubaiIconBitmap{}}

func loadKubaiIconBitmap(name, tint string) *kubaiIconBitmap {
	if !isKubaiIconName(name) || !isKubaiIconTint(tint) {
		return invalidKubaiIconBitmap
	}
	key := name + "\x00" + tint
	kubaiIconCache.Lock()
	defer kubaiIconCache.Unlock()
	if entry, ok := kubaiIconCache.items[key]; ok {
		return entry
	}
	entry := &kubaiIconBitmap{loaded: true}
	kubaiIconCache.items[key] = entry
	if !kubaiIconCache.exeDone {
		kubaiIconCache.exePath, _ = os.Executable()
		kubaiIconCache.exeDone = true
	}
	for _, path := range kubaiIconCandidates(kubaiIconCache.exePath, name, tint) {
		f, err := os.Open(path)
		if err != nil {
			continue
		}
		st, statErr := f.Stat()
		if statErr != nil || st.Size() <= 0 || st.Size() > kubaiIconMaxPNGBytes {
			f.Close()
			continue
		}
		img, err := decodeKubaiIconPNG(f)
		f.Close()
		if err != nil {
			continue
		}
		w, h, stride, pixels := premultipliedBGRA(img)
		if w != kubaiIconPixelSize || h != kubaiIconPixelSize || stride != kubaiIconPixelSize*4 || len(pixels) != stride*h {
			continue
		}
		memDC, _, _ := gdi.NewProc("CreateCompatibleDC").Call(0)
		if memDC == 0 {
			return entry
		}
		header := struct {
			Size                   uint32
			Width, Height          int32
			Planes, BitCount       uint16
			Compression, SizeImage uint32
			XPels, YPels           int32
			Colors, Important      uint32
		}{Size: 40, Width: int32(w), Height: -int32(h), Planes: 1, BitCount: 32}
		var bits unsafe.Pointer
		bmp, _, _ := gdi.NewProc("CreateDIBSection").Call(memDC, addr(&header), 0, addr(&bits), 0, 0)
		if bmp == 0 || bits == nil {
			gdi.NewProc("DeleteDC").Call(memDC)
			return entry
		}
		copy(unsafe.Slice((*byte)(bits), len(pixels)), pixels)
		if prev, _, _ := selectGDI.Call(memDC, bmp); prev == 0 {
			gdi.NewProc("DeleteObject").Call(bmp)
			gdi.NewProc("DeleteDC").Call(memDC)
			return entry
		}
		entry.dc, entry.bmp = memDC, bmp
		entry.width, entry.height = int32(w), int32(h)
		entry.ready = true
		return entry
	}
	return entry
}

// drawKubaiIcon alpha-blends a cached 32bpp DIB into r (aspect-fitted square, centered).
// Cached bitmaps and their memory DCs live for the process lifetime and are never
// freed mid-paint; returns false so callers can fall back to vector drawing.
func drawKubaiIcon(dc uintptr, name, tint string, r uiRect) bool {
	if dc == 0 {
		return false
	}
	entry := loadKubaiIconBitmap(name, tint)
	if entry == nil || !entry.ready || entry.dc == 0 {
		return false
	}
	w, h := r.R-r.L, r.B-r.T
	if w <= 0 || h <= 0 {
		return false
	}
	side := min(w, h)
	dx := r.L + (w-side)/2
	dy := r.T + (h-side)/2
	// BLENDFUNCTION by value: BlendOp=0 (AC_SRC_OVER), Flags=0, SrcAlpha=255, AlphaFormat=1.
	ret, _, _ := procAlphaBlend.Call(
		dc, signed(dx), signed(dy), signed(side), signed(side),
		entry.dc, 0, 0, signed(entry.width), signed(entry.height),
		0x01FF0000,
	)
	return ret != 0
}

func drawKubaiIconCentered(dc uintptr, name, tint string, cx, cy, size int32) bool {
	return drawKubaiIcon(dc, name, tint, uiRect{cx - size/2, cy - size/2, cx + size/2, cy + size/2})
}

func drawKubaiOr(dc uintptr, name, tint string, r uiRect, fallback func()) bool {
	if drawKubaiIcon(dc, name, tint, r) {
		return true
	}
	if fallback != nil {
		fallback()
	}
	return false
}
