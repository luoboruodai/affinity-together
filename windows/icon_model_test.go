package main

import (
	"bytes"
	"encoding/binary"
	"hash/crc32"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

var s1KubaiTints = []string{"ink", "accent", "muted", "light"}

func s1EncodePNG(t *testing.T, w, h int) []byte {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.SetNRGBA(x, y, color.NRGBA{R: 20, G: 60, B: 40, A: 255})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatalf("encode %dx%d png: %v", w, h, err)
	}
	return buf.Bytes()
}

func s1Chunk(kind string, payload []byte) []byte {
	var out bytes.Buffer
	_ = binary.Write(&out, binary.BigEndian, uint32(len(payload)))
	chunk := append([]byte(kind), payload...)
	out.Write(chunk)
	_ = binary.Write(&out, binary.BigEndian, crc32.ChecksumIEEE(chunk))
	return out.Bytes()
}

func s1IHDRPNG(w, h uint32) []byte {
	var ihdr bytes.Buffer
	_ = binary.Write(&ihdr, binary.BigEndian, w)
	_ = binary.Write(&ihdr, binary.BigEndian, h)
	ihdr.Write([]byte{8, 6, 0, 0, 0}) // 8-bit RGBA
	out := append([]byte{0x89, 'P', 'N', 'G', 0x0d, 0x0a, 0x1a, 0x0a}, s1Chunk("IHDR", ihdr.Bytes())...)
	// DecodeConfig stops at the IDAT chunk header without decoding any pixel rows.
	out = append(out, s1Chunk("IDAT", nil)...)
	return append(out, s1Chunk("IEND", nil)...)
}

func s1WriteFile(t *testing.T, path string, data []byte) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestS1KubaiIconPathPriorityAndWhitelist(t *testing.T) {
	exeDir := filepath.Join(t.TempDir(), "Together Win")
	exe := filepath.Join(exeDir, "Together.exe")
	cands := kubaiIconCandidates(exe, "bell", "ink")
	if len(cands) == 0 {
		t.Fatal("expected candidates for valid name/tint")
	}
	wantFirst := filepath.Join(exeDir, "resources", "assets", "kubai-icons", "bell-ink.png")
	if cands[0] != wantFirst {
		t.Fatalf("first candidate = %q, want exe-adjacent packaged path %q", cands[0], wantFirst)
	}
	seen := map[string]bool{}
	seenRel := false
	for _, c := range cands {
		if seen[c] {
			t.Fatalf("duplicate candidate %q", c)
		}
		seen[c] = true
		if filepath.IsAbs(c) {
			if seenRel {
				t.Fatalf("exe-absolute candidate %q must precede dev relative paths", c)
			}
		} else {
			seenRel = true
		}
	}
	wantDev := filepath.Clean(filepath.Join("windows", "assets", "kubai-icons", "bell-ink.png"))
	if cands[len(cands)-1] != wantDev {
		t.Fatalf("last dev fallback = %q, want %q", cands[len(cands)-1], wantDev)
	}

	noExe := kubaiIconCandidates("", "bell", "accent")
	wantNoExeFirst := filepath.Clean(filepath.Join("resources", "assets", "kubai-icons", "bell-accent.png"))
	if len(noExe) == 0 || noExe[0] != wantNoExeFirst {
		t.Fatalf("empty exePath candidates = %v, want relative packaged first %q", noExe, wantNoExeFirst)
	}

	for _, tint := range s1KubaiTints {
		if !isKubaiIconTint(tint) {
			t.Fatalf("expected whitelist tint %q", tint)
		}
	}
	for _, badTint := range []string{"", "bogus", "../ink", "INK", "accent.png"} {
		if isKubaiIconTint(badTint) {
			t.Fatalf("unexpected tint accepted: %q", badTint)
		}
		if _, ok := kubaiIconFileName("bell", badTint); ok {
			t.Fatalf("kubaiIconFileName accepted bad tint %q", badTint)
		}
		if got := kubaiIconCandidates(exe, "bell", badTint); got != nil {
			t.Fatalf("kubaiIconCandidates accepted bad tint %q: %v", badTint, got)
		}
	}
	for _, badName := range []string{"", "../bell", "bell/../x", "heart-solid"} {
		if got := kubaiIconCandidates(exe, badName, "ink"); got != nil {
			t.Fatalf("kubaiIconCandidates accepted bad name %q: %v", badName, got)
		}
	}
}

func TestS1KubaiIconDecodeRejectsBadDimensionsBeforePixels(t *testing.T) {
	good, err := decodeKubaiIconPNG(bytes.NewReader(s1EncodePNG(t, 48, 48)))
	if err != nil || good.Bounds().Dx() != 48 || good.Bounds().Dy() != 48 {
		t.Fatalf("valid 48x48 PNG rejected: %v", err)
	}
	for _, dim := range [][2]int{{1, 1}, {32, 32}, {47, 48}, {48, 49}, {96, 96}} {
		raw := s1EncodePNG(t, dim[0], dim[1])
		if _, err := decodeKubaiIconPNG(bytes.NewReader(raw)); err == nil {
			t.Fatalf("expected %dx%d PNG to be rejected", dim[0], dim[1])
		}
	}
	// Huge IHDR (60000x60000) with no valid IDAT data: must fail on header size check,
	// not attempt a multi-GB pixel allocation or report an IDAT decode error.
	huge, err := decodeKubaiIconPNG(bytes.NewReader(s1IHDRPNG(60000, 60000)))
	if err == nil || huge != nil {
		t.Fatalf("huge IHDR must be rejected, got img=%v err=%v", huge, err)
	}
	if !strings.Contains(err.Error(), "unexpected kubai icon size") {
		t.Fatalf("huge IHDR rejected by wrong stage (wanted size precheck): %v", err)
	}
	if _, err := decodeKubaiIconPNG(bytes.NewReader([]byte("not a png"))); err == nil {
		t.Fatal("garbage bytes must fail decode")
	}
	if _, err := decodeKubaiIconPNG(nil); err == nil {
		t.Fatal("nil reader must fail decode")
	}
}

func TestS1KubaiIconCandidateFallbackSkipsCorruptResource(t *testing.T) {
	exeDir := t.TempDir()
	exe := filepath.Join(exeDir, "Together.exe")
	name, tint := "check", "accent"
	first := filepath.Join(exeDir, "resources", "assets", "kubai-icons", "check-accent.png")
	second := filepath.Join(exeDir, "assets", "kubai-icons", "check-accent.png")
	// First (preferred) candidate has wrong pixel dimensions; second is valid.
	s1WriteFile(t, first, s1EncodePNG(t, 64, 64))
	s1WriteFile(t, second, s1EncodePNG(t, 48, 48))

	var accepted []string
	for _, p := range kubaiIconCandidates(exe, name, tint) {
		f, err := os.Open(p)
		if err != nil {
			continue
		}
		img, err := decodeKubaiIconPNG(f)
		f.Close()
		if err == nil && img.Bounds().Dx() == 48 && img.Bounds().Dy() == 48 {
			accepted = append(accepted, p)
		}
	}
	if len(accepted) == 0 || accepted[0] != second {
		t.Fatalf("first accepted candidate = %v, want valid second exe candidate %q", accepted, second)
	}
	for _, p := range accepted {
		if p == first {
			t.Fatalf("bad-size first candidate %q must never be accepted", first)
		}
	}
}

func TestS1KubaiIconPremultiplyTransparentAndSubImage(t *testing.T) {
	img := image.NewNRGBA(image.Rect(10, 20, 12, 21))
	img.SetNRGBA(10, 20, color.NRGBA{R: 250, G: 120, B: 80, A: 0})
	img.SetNRGBA(11, 20, color.NRGBA{R: 200, G: 40, B: 100, A: 128})
	w, h, stride, data := premultipliedBGRA(img)
	if w != 2 || h != 1 || stride != 8 || len(data) != 8 {
		t.Fatalf("unexpected premultiplied layout: %d %d %d %d", w, h, stride, len(data))
	}
	if data[0] != 0 || data[1] != 0 || data[2] != 0 || data[3] != 0 {
		t.Fatalf("alpha=0 pixel must have zeroed BGRA, got %v", data[:4])
	}
	// R=200*128/255 = 100 (rounded), G=40*128/255 = 20, B=100*128/255 = 50 -> BGRA 50,20,100,128.
	if data[4] != 50 || data[5] != 20 || data[6] != 100 || data[7] != 128 {
		t.Fatalf("premultiplied BGRA mismatch: %v", data[4:])
	}
	if w, h, s, d := premultipliedBGRA(image.NewNRGBA(image.Rect(0, 0, 0, 10))); w != 0 || h != 0 || s != 0 || d != nil {
		t.Fatalf("zero-width image must return empty result: %d %d %d %d", w, h, s, len(d))
	}
}

func TestS1KubaiIconAll132AssetsValid48x48(t *testing.T) {
	if len(kubaiIconNameSet) != 33 {
		t.Fatalf("kubaiIconNameSet size = %d, want 33", len(kubaiIconNameSet))
	}
	wantFiles := map[string]bool{}
	count := 0
	for name := range kubaiIconNameSet {
		for _, tint := range s1KubaiTints {
			fn, ok := kubaiIconFileName(name, tint)
			if !ok || fn != name+"-"+tint+".png" {
				t.Fatalf("unexpected filename %q for %s/%s", fn, name, tint)
			}
			wantFiles[fn] = true
			raw, err := os.ReadFile(filepath.Join("assets", "kubai-icons", fn))
			if err != nil {
				t.Fatalf("missing asset %s: %v", fn, err)
			}
			img, err := decodeKubaiIconPNG(bytes.NewReader(raw))
			if err != nil {
				t.Fatalf("decode asset %s: %v", fn, err)
			}
			w, h, stride, pixels := premultipliedBGRA(img)
			if w != 48 || h != 48 || stride != 192 || len(pixels) != 192*48 {
				t.Fatalf("asset %s premultiplied shape %dx%d stride %d", fn, w, h, stride)
			}
			hasAlpha, hasOpaque := false, false
			for i := 0; i < len(pixels); i += 4 {
				if pixels[i+3] == 0 {
					hasAlpha = true
					if pixels[i] != 0 || pixels[i+1] != 0 || pixels[i+2] != 0 {
						t.Fatalf("asset %s transparent pixel has non-zero BGR at %d", fn, i)
					}
				} else {
					hasOpaque = true
				}
			}
			if !hasAlpha || !hasOpaque {
				t.Fatalf("asset %s lacks expected transparency or visible pixels (alpha=%v opaque=%v)", fn, hasAlpha, hasOpaque)
			}
			count++
		}
	}
	entries, err := os.ReadDir(filepath.Join("assets", "kubai-icons"))
	if err != nil {
		t.Fatal(err)
	}
	diskPNGs := 0
	for _, e := range entries {
		if !e.IsDir() && strings.HasSuffix(e.Name(), ".png") {
			diskPNGs++
			if !wantFiles[e.Name()] {
				t.Fatalf("orphan PNG not in whitelist: %s", e.Name())
			}
		}
	}
	if count != 132 || len(wantFiles) != 132 || diskPNGs != 132 {
		t.Fatalf("asset counts mismatch: checked=%d wantSet=%d diskPNG=%d (want 132 each)", count, len(wantFiles), diskPNGs)
	}
}
