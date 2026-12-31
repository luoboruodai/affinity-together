package main

import (
	"fmt"
	"image"
	"image/color"
	"image/png"
	"io"
	"path/filepath"
)

const kubaiIconPixelSize = 48

var kubaiIconNameSet = map[string]bool{
	"search": true, "smile": true, "send": true, "bell": true, "more-horizontal": true,
	"plus": true, "x": true, "check": true, "arrow-up": true, "crosshair": true,
	"message-circle": true, "message-square": true, "reply": true, "corner-up-left": true,
	"users": true, "user": true, "pin": true, "sliders": true, "settings": true,
	"clock": true, "sparkles": true, "heart": true, "eye": true, "chevron-left": true,
	"chevron-right": true, "chevron-down": true, "loader-circle": true, "rotate-cw": true,
	"circle-alert": true, "info": true, "wifi-off": true, "palette": true, "cursor": true,
}

func isKubaiIconName(name string) bool { return kubaiIconNameSet[name] }

func isKubaiIconTint(tint string) bool {
	switch tint {
	case "ink", "accent", "muted", "light":
		return true
	default:
		return false
	}
}

func normalizeKubaiTint(tint string) string {
	switch tint {
	case "ink", "accent", "muted", "light":
		return tint
	default:
		return "ink"
	}
}

func kubaiIconFileName(name, tint string) (string, bool) {
	if !isKubaiIconName(name) || !isKubaiIconTint(tint) {
		return "", false
	}
	return name + "-" + tint + ".png", true
}

// kubaiIconCandidates returns deduplicated candidate paths in trust order:
// 1. exe-adjacent packaged resources (<exeDir>/resources/assets/kubai-icons),
// 2. other exe-adjacent asset folders,
// 3. development relative paths (never preferred over the installed bundle's assets).
func kubaiIconCandidates(exePath, name, tint string) []string {
	file, ok := kubaiIconFileName(name, tint)
	if !ok {
		return nil
	}
	raw := make([]string, 0, 5)
	if exePath != "" {
		dir := filepath.Dir(exePath)
		raw = append(raw,
			filepath.Join(dir, "resources", "assets", "kubai-icons", file),
			filepath.Join(dir, "assets", "kubai-icons", file),
		)
	}
	raw = append(raw,
		filepath.Join("resources", "assets", "kubai-icons", file),
		filepath.Join("assets", "kubai-icons", file),
		filepath.Join("windows", "assets", "kubai-icons", file),
	)
	seen := map[string]bool{}
	out := make([]string, 0, len(raw))
	for _, p := range raw {
		p = filepath.Clean(p)
		if !seen[p] {
			seen[p] = true
			out = append(out, p)
		}
	}
	return out
}

// decodeKubaiIconPNG checks the IHDR dimensions via DecodeConfig before decoding
// pixel data, so malformed or oversized PNG headers cannot trigger large allocations.
func decodeKubaiIconPNG(rs io.ReadSeeker) (image.Image, error) {
	if rs == nil {
		return nil, fmt.Errorf("nil png reader")
	}
	cfg, err := png.DecodeConfig(rs)
	if err != nil {
		return nil, err
	}
	if cfg.Width != kubaiIconPixelSize || cfg.Height != kubaiIconPixelSize {
		return nil, fmt.Errorf("unexpected kubai icon size %dx%d (want %dx%d)", cfg.Width, cfg.Height, kubaiIconPixelSize, kubaiIconPixelSize)
	}
	if _, err := rs.Seek(0, io.SeekStart); err != nil {
		return nil, err
	}
	img, err := png.Decode(rs)
	if err != nil {
		return nil, err
	}
	if b := img.Bounds(); b.Dx() != kubaiIconPixelSize || b.Dy() != kubaiIconPixelSize {
		return nil, fmt.Errorf("decoded kubai icon bounds %v mismatch", b)
	}
	return img, nil
}

// premultipliedBGRA converts straight-alpha image pixels into top-down BGRA bytes
// suitable for a 32bpp CreateDIBSection (biHeight negative) drawn via AlphaBlend.
func premultipliedBGRA(img image.Image) (width, height, stride int, data []byte) {
	if img == nil {
		return 0, 0, 0, nil
	}
	b := img.Bounds()
	width, height = b.Dx(), b.Dy()
	if width <= 0 || height <= 0 {
		return 0, 0, 0, nil
	}
	const maxInt = int(^uint(0) >> 1)
	if width > maxInt/4 {
		return 0, 0, 0, nil
	}
	stride = width * 4
	if height > maxInt/stride {
		return 0, 0, 0, nil
	}
	data = make([]byte, stride*height)
	for y := 0; y < height; y++ {
		row := y * stride
		for x := 0; x < width; x++ {
			c := color.NRGBAModel.Convert(img.At(b.Min.X+x, b.Min.Y+y)).(color.NRGBA)
			a := uint32(c.A)
			i := row + x*4
			data[i+0] = byte((uint32(c.B)*a + 127) / 255)
			data[i+1] = byte((uint32(c.G)*a + 127) / 255)
			data[i+2] = byte((uint32(c.R)*a + 127) / 255)
			data[i+3] = c.A
		}
	}
	return width, height, stride, data
}
