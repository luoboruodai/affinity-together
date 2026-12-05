//go:build windows

package main

import (
	"fmt"
	"math"
	"time"
)

// DelayedFlag implements the 300ms delay + 500ms minimum visibility rule
// matching Mac's PendingGlyph so quick responses never flash a spinner.
type delayedFlag struct {
	active    bool
	visible   bool
	startedAt time.Time
	shownAt   time.Time
}

func (f *delayedFlag) update(active bool, now time.Time) bool {
	if active {
		if !f.active {
			f.active = true
			f.startedAt = now
		}
		if !f.visible && now.Sub(f.startedAt) >= 300*time.Millisecond {
			f.visible = true
			f.shownAt = now
		}
		return f.visible
	}
	f.active = false
	if f.visible && now.Sub(f.shownAt) >= 500*time.Millisecond {
		f.visible = false
	}
	return f.visible
}

// springCurve samples a damped harmonic spring (stiffness=600, mass=1) at elapsed seconds.
func springProgress(elapsed, damping float64) float64 {
	if elapsed <= 0 {
		return 0
	}
	if elapsed >= 0.65 {
		return 1
	}
	const k = 600.0
	omega0 := math.Sqrt(k)
	zeta := damping / (2.0 * omega0)
	if zeta >= 1.0 {
		return 1 - math.Exp(-omega0*elapsed)*(1+omega0*elapsed)
	}
	omegaD := omega0 * math.Sqrt(1-zeta*zeta)
	decay := math.Exp(-zeta * omega0 * elapsed)
	val := 1 - decay*(math.Cos(omegaD*elapsed)+(zeta*omega0/omegaD)*math.Sin(omegaD*elapsed))
	return val
}

func easeOutCubic(t float64) float64 {
	t = math.Max(0, math.Min(1, t))
	u := 1 - t
	return 1 - u*u*u
}

func formatBytes(bytes int) string {
	if bytes >= 1024*1024 {
		return fmt.Sprintf("%.1f MB", float64(bytes)/1048576.0)
	}
	if bytes >= 1024 {
		return fmt.Sprintf("%d KB", bytes/1024)
	}
	return fmt.Sprintf("%d B", bytes)
}
