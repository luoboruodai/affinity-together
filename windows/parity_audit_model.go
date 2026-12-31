package main

import (
	"math"
	"strings"
)

// Pure parity reference helpers for W4 audit. All identifiers use the
// parityAudit prefix to stay collision-free while W1–W3 edit sibling files.
// Sources: native/EmptyStateView.swift (EmptyStateCopy), StatusBarView.swift
// (StatusBarPresentation.make / StatusProgressCapsule), Bridge.swift (progress),
// main.swift (followHost / work area), Panel.swift (Avatar.defaultInk).

// ---- WCAG contrast on Win32 COLORREF (0x00BBGGRR) ----

func parityAuditLinearChannel(v uint32) float64 {
	c := float64(v&0xFF) / 255.0
	if c <= 0.04045 {
		return c / 12.92
	}
	return math.Pow((c+0.055)/1.055, 2.4)
}

func parityAuditLuminanceColorRef(c uint32) float64 {
	r := parityAuditLinearChannel(c & 0xFF)
	g := parityAuditLinearChannel(c >> 8)
	b := parityAuditLinearChannel(c >> 16)
	return 0.2126*r + 0.7152*g + 0.0722*b
}

func parityAuditContrastColorRef(a, b uint32) float64 {
	la, lb := parityAuditLuminanceColorRef(a), parityAuditLuminanceColorRef(b)
	if la < lb {
		la, lb = lb, la
	}
	return (la + 0.05) / (lb + 0.05)
}

// parityAuditAvatarInk mirrors Panel.swift Avatar.defaultInk: pick white or ink,
// whichever has higher contrast against the member color.
func parityAuditAvatarInk(memberColorRef uint32) uint32 {
	white := colorFromSRGB(0xFFFFFF)
	if parityAuditContrastColorRef(memberColorRef, white) >= parityAuditContrastColorRef(memberColorRef, cInk) {
		return white
	}
	return cInk
}

// ---- EmptyStateCopy parity (native/EmptyStateView.swift:13-49) ----

func parityAuditErrorTitle(raw string) string {
	s := strings.ToLower(raw)
	if strings.Contains(s, "econnreset") || strings.Contains(s, "socket") || strings.Contains(s, "closed") ||
		strings.Contains(raw, "已退出") || strings.Contains(raw, "已关闭") {
		return "连接断开了"
	}
	if strings.Contains(s, "timeout") || strings.Contains(s, "timedout") || strings.Contains(raw, "超时") {
		return "连接超时了"
	}
	if strings.Contains(s, "enotfound") || strings.Contains(s, "eai_again") || strings.Contains(s, "network") || strings.Contains(raw, "网络") {
		return "网络连接不可用"
	}
	if strings.Contains(raw, "需要 Node") {
		return "协作服务未就绪"
	}
	if strings.Contains(raw, "令牌") || strings.Contains(raw, "房间不存在") {
		return "房间令牌有问题"
	}
	return "暂时连不上房间"
}

func parityAuditRoomErrorTitle(raw string) string {
	title := parityAuditErrorTitle(raw)
	if title != "暂时连不上房间" {
		return title
	}
	lower := strings.ToLower(raw)
	if strings.Contains(raw, "断开") || strings.Contains(raw, "重连") || strings.Contains(lower, "offline") {
		return "连接断开了"
	}
	return "操作未完成"
}

func parityAuditErrorReassurance(raw string) string {
	switch parityAuditErrorTitle(raw) {
	case "协作服务未就绪":
		return "需要本机安装 Node.js 22 或更新版本，安装后重新打开面板。"
	case "房间令牌有问题":
		return "核对一下 10 位房间令牌，或让房主重新发一次。"
	case "网络连接不可用":
		return "检查网络或系统代理后重试，本地输入的草稿还在。"
	default:
		return "连接恢复后会自动重新同步，本地输入的草稿还在。"
	}
}

// parityAuditWarningPresentation mirrors StatusBarPresentation.make warning branch:
// pause/status/error stay distinct (Mac never merges m.status into pause), and
// ONLY pause (cleanPause) offers the 恢复 button (showsResume).
func parityAuditWarningPresentation(pause, status, errText string) (title string, showsResume bool) {
	cleanPause := strings.TrimSpace(pause)
	cleanStatus := strings.TrimSpace(status)
	cleanError := strings.TrimSpace(errText)
	if cleanPause != "" {
		return "画布同步已暂停", true
	}
	if cleanStatus != "" {
		lower := strings.ToLower(cleanStatus)
		if strings.Contains(cleanStatus, "断开") || strings.Contains(cleanStatus, "重连") || strings.Contains(lower, "offline") {
			return "连接中断，正在重连", false
		}
		return "网络连接有波动", false
	}
	return parityAuditRoomErrorTitle(cleanError), false
}

// ---- Progress stage mapping (Bridge.swift:535-546) ----

// parityAuditStartStageTitle maps core progress stage keys to Mac start stage
// titles. ok=false means Mac keeps its previous stage string (default: break).
func parityAuditStartStageTitle(stage string, total int) (title string, ok bool) {
	switch stage {
	case "resolvingInvite":
		return "正在查找房间", true
	case "sharingDocument":
		if total > 0 {
			return "正在上传房间文档", true
		}
		return "正在准备共享文档", true
	case "downloadingDocument":
		return "正在下载房主文档", true
	case "openingDocument":
		return "正在打开协作文档", true
	case "readingDocument":
		return "正在读取 Affinity 文档", true
	case "creatingRoom":
		return "正在创建房间", true
	case "joiningRoom":
		return "正在核对文档并加入房间", true
	}
	return "", false
}

// ---- Indeterminate progress capsule geometry (StatusBarView.swift:262-271) ----

// parityAuditIndeterminateSegment computes segment width and offsetX inside a
// track of width trackW. reduceMotion pins the segment at the CENTER of the track
// (offsetX = travel/2, phase-independent), never left-anchored.
func parityAuditIndeterminateSegment(trackW int32, reduceMotion bool, phase float64) (offsetX, segW int32) {
	if trackW <= 0 {
		return 0, 0
	}
	minW := int32(44)
	if trackW < minW {
		minW = trackW
	}
	segW = int32(math.Round(float64(trackW) * 0.32))
	if segW < minW {
		segW = minW
	}
	if segW > trackW {
		segW = trackW
	}
	travel := float64(trackW - segW)
	if reduceMotion {
		return int32(math.Round(travel * 0.5)), segW
	}
	if phase < 0 {
		phase = 0
	}
	if phase > 1 {
		phase = 1
	}
	return int32(math.Round(phase * travel)), segW
}

// ---- Window DPI / multi-monitor work area geometry ----

// parityAuditScaleRectDimension converts a physical pixel dimension from one
// monitor DPI to another (WM_DPICHANGED suggested rect semantics).
func parityAuditScaleForDPI(value, fromDPI, toDPI int32) int32 {
	if fromDPI <= 0 {
		fromDPI = 96
	}
	if toDPI <= 0 {
		toDPI = 96
	}
	return int32(math.Round(float64(value) * float64(toDPI) / float64(fromDPI)))
}

// parityAuditFitRectToWorkArea shrinks if needed and moves (x,y,w,h) entirely
// inside the monitor rcWork (which may have negative origin on secondary
// monitors). Never confuses rcMonitor with rcWork (taskbar area excluded).
func parityAuditFitRectToWorkArea(x, y, w, h, workL, workT, workR, workB int32) (nx, ny, nw, nh int32) {
	areaW := max(int32(1), workR-workL)
	areaH := max(int32(1), workB-workT)
	nw = min(max(int32(1), w), areaW)
	nh = min(max(int32(1), h), areaH)
	nx = min(max(x, workL), workR-nw)
	ny = min(max(y, workT), workB-nh)
	return
}

// parityAuditDockTopRight mirrors main.swift followHost() (setFrameTopLeftPoint
// converted from AppKit bottom-up to Win32 top-down screen coordinates):
// x = max(safe.minX, min(safe.maxX - w, host.maxX - w - 12))
// y = min(workBottom - h, max(workTop, hostTop + 62))  (62px below host's top edge,
// 12px inset from host's right edge, always fully inside monitor rcWork).
func parityAuditDockTopRight(hostL, hostT, hostR, hostB, workL, workT, workR, workB, w, h int32) (x, y int32) {
	_ = hostL
	_ = hostB
	_, _, cw, ch := parityAuditFitRectToWorkArea(0, 0, w, h, workL, workT, workR, workB)
	x = max(workL, min(workR-cw, hostR-cw-12))
	y = min(workB-ch, max(workT, hostT+62))
	return
}
