//go:build windows

package main

import (
	"fmt"
	"math"
)

// Pure spring/byte helpers shared by Windows drawing paths (file name suffix scopes to Windows).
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
	return 1 - decay*(math.Cos(omegaD*elapsed)+(zeta*omega0/omegaD)*math.Sin(omegaD*elapsed))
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
