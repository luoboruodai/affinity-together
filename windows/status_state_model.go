package main

import (
	"fmt"
	"math"
	"strings"
)

type statusInput struct {
	Joined, Ready, Busy, Recovering, Spectator, Closed, Aligned bool
	PausedStatus, Issue, Stage, AlignHint, PostError, Notice    string
	OnlineCount                                                 int
	TransferLoaded, TransferTotal, TransferETA                  int
}

type statusBarState struct {
	Kind                 string
	Text, Detail, Icon   string
	Dot, DotOnline       bool
	Indeterminate        bool
	Progress             float64
	PercentText, ETAText string
	RecoverLabel         string
	ShowRecover          bool
}

func truncateStatusText(s string, maxRunes int) string {
	r := []rune(strings.TrimSpace(s))
	if len(r) <= maxRunes || maxRunes < 2 {
		return string(r)
	}
	return string(r[:maxRunes-1]) + "…"
}

func formatStatusETA(seconds int) string {
	if seconds <= 0 {
		return "估算中"
	}
	if seconds < 60 {
		return fmt.Sprintf("约 %d 秒", seconds)
	}
	if seconds < 3600 {
		m := (seconds + 30) / 60
		if m > 59 {
			m = 59
		}
		return fmt.Sprintf("约 %d 分钟", m)
	}
	return fmt.Sprintf("约 %d 小时", (seconds+1800)/3600)
}

func formatTransferBytes(n int) string {
	if n < 0 {
		n = 0
	}
	switch {
	case n >= 1024*1024:
		return fmt.Sprintf("%.1f MB", float64(n)/(1024*1024))
	case n >= 1024:
		return fmt.Sprintf("%.0f KB", float64(n)/1024)
	default:
		return fmt.Sprintf("%d B", n)
	}
}

func statusStageText(stage string) string {
	switch stage {
	case "sharingDocument":
		return "正在上传文档"
	case "downloadingDocument":
		return "正在下载文档"
	case "readingDocument":
		return "正在读取文档"
	case "creatingRoom":
		return "正在创建房间"
	case "joiningRoom", "resolvingInvite":
		return "正在核对并入房"
	case "openingDocument":
		return "正在打开文档"
	case "preparing", "syncing":
		return "正在同步"
	}
	if strings.TrimSpace(stage) != "" {
		return truncateStatusText(stage, 14)
	}
	return "正在同步"
}

func computeStatusBar(in statusInput) statusBarState {
	pct, pctText, etaText := 0, "", ""
	if in.TransferTotal > 0 {
		frac := math.Max(0, math.Min(1, float64(in.TransferLoaded)/float64(in.TransferTotal)))
		pct = int(math.Round(frac * 100))
		pctText = fmt.Sprintf("%d%%", pct)
		if in.TransferLoaded >= in.TransferTotal {
			etaText = "即将完成"
		} else {
			etaText = formatStatusETA(in.TransferETA)
		}
	}
	detailProgress := func() string {
		if in.TransferTotal > 0 {
			s := fmt.Sprintf("%s %d%%（%s / %s，%s）", statusStageText(in.Stage), pct, formatTransferBytes(in.TransferLoaded), formatTransferBytes(in.TransferTotal), etaText)
			return s
		}
		return statusStageText(in.Stage) + "…"
	}

	if !in.Joined {
		if in.Busy {
			st := statusBarState{Kind: "progress", Text: statusStageText(in.Stage), Icon: "loader-circle", Progress: -1, Indeterminate: true, Detail: detailProgress() + "。可点右侧取消中止。"}
			if in.TransferTotal > 0 {
				st.Indeterminate = false
				st.Progress = math.Max(0, math.Min(1, float64(in.TransferLoaded)/float64(in.TransferTotal)))
				st.PercentText, st.ETAText = pctText, etaText
			}
			return st
		}
		if strings.TrimSpace(in.Issue) != "" {
			return statusBarState{Kind: "issue", Text: truncateStatusText(in.Issue, 36), Detail: in.Issue, Icon: "circle-alert"}
		}
		if !in.Ready {
			return statusBarState{Kind: "idle", Text: "正在启动本地协作服务…", Detail: "正在启动本地协作服务，请稍候。", Dot: true}
		}
		return statusBarState{Kind: "idle", Text: "准备就绪", Detail: "输入昵称后即可创建或加入房间。", Dot: true, DotOnline: true}
	}

	// Mac checks roomClosed first: a closed room never offers retry/resume from stale state.
	if in.Closed {
		return statusBarState{Kind: "issue", Text: "房间已结束", Detail: "房间已结束，已有讨论仍可查看，离开后可重新加入新房间。", Icon: "circle-alert"}
	}
	if strings.TrimSpace(in.PostError) != "" {
		return statusBarState{Kind: "issue", Text: "发送未送达 · 点右侧重试", Detail: in.PostError, Icon: "circle-alert", ShowRecover: true, RecoverLabel: "重试"}
	}
	if in.Recovering {
		return statusBarState{Kind: "progress", Text: "正在检查连接…", Detail: "正在检查文档与房间连接，恢复后会自动继续。", Icon: "loader-circle", Indeterminate: true, Progress: -1}
	}
	if strings.TrimSpace(in.PausedStatus) != "" {
		return statusBarState{Kind: "issue", Text: "同步已暂停", Detail: in.PausedStatus, Icon: "circle-alert", ShowRecover: true, RecoverLabel: "恢复"}
	}
	if strings.TrimSpace(in.Issue) != "" {
		return statusBarState{Kind: "issue", Text: truncateStatusText(in.Issue, 20), Detail: in.Issue, Icon: "circle-alert", ShowRecover: true, RecoverLabel: "恢复"}
	}
	if in.TransferTotal > 0 || in.Stage != "" || in.Busy {
		st := statusBarState{Kind: "progress", Text: statusStageText(in.Stage), Detail: detailProgress(), Indeterminate: true, Progress: -1}
		if in.TransferTotal > 0 {
			st.Indeterminate = false
			st.Progress = math.Max(0, math.Min(1, float64(in.TransferLoaded)/float64(in.TransferTotal)))
			st.PercentText, st.ETAText = pctText, etaText
		}
		return st
	}
	if in.Spectator {
		return statusBarState{Kind: "idle", Text: "仅聊天", Detail: spectatorOnlyChatText + "：可正常发言和回应，暂不同步文档修改。", Icon: "eye"}
	}
	if strings.Contains(in.AlignHint, "依次点两个对角") {
		return statusBarState{Kind: "idle", Text: "画布对齐中", Detail: in.AlignHint, Icon: "crosshair"}
	}
	if in.Aligned {
		detail := "画布已对齐，改动会实时同步。"
		if in.Notice != "" && in.Notice != "已复制房间令牌" {
			detail = in.Notice + " · " + detail
		}
		return statusBarState{Kind: "idle", Text: "已对齐", Detail: detail, Dot: true, DotOnline: true}
	}
	detail := fmt.Sprintf("已连接房间，%d 人在线。点右上角准星对齐画布后可同步图层位置。", max(0, in.OnlineCount))
	return statusBarState{Kind: "idle", Text: fmt.Sprintf("已连接 · %d 人在线", max(0, in.OnlineCount)), Detail: detail, Dot: true, DotOnline: true}
}

type emptyStateSpec struct {
	Kind                            string
	Icon, Title, Desc               string
	PrimaryLabel, PrimaryAction     string
	SecondaryLabel, SecondaryAction string
	Compact                         bool
}

func emptySearchTitle(query string) string {
	q := strings.TrimSpace(query)
	if q == "" {
		return "暂无可用表情"
	}
	return fmt.Sprintf("没有找到「%s」", truncateStatusText(q, 14))
}

func buildEmptyState(kind, query string, spectator, canvasAvailable bool) emptyStateSpec {
	switch kind {
	case "search-empty":
		spec := emptyStateSpec{Kind: kind, Icon: "search", Title: emptySearchTitle(query), Desc: "换个关键词试试，或清空搜索浏览全部表情", Compact: true}
		if strings.TrimSpace(query) != "" {
			spec.PrimaryLabel, spec.PrimaryAction = "清空搜索", "clear-search"
		}
		return spec
	case "activity":
		return emptyStateSpec{Kind: kind, Icon: "clock", Title: "暂无动态", Desc: "成员的移动和修改会出现在这里"}
	case "comments":
		if spectator {
			return emptyStateSpec{
				Kind: "spectator", Icon: "eye", Title: "仅聊天模式",
				Desc:           "文档不同，暂不同步评论，可参与发言",
				SecondaryLabel: "切到发言", SecondaryAction: "switch-chat",
			}
		}
		spec := emptyStateSpec{
			Kind: kind, Icon: "message-square", Title: "还没有评论",
			Desc:           "选图层，或点「画布选点」标位置",
			SecondaryLabel: "切到发言", SecondaryAction: "switch-chat",
		}
		if canvasAvailable {
			spec.PrimaryLabel, spec.PrimaryAction = "画布选点", "place-comment"
		} else {
			spec.Desc = "先在 Affinity 对齐画布再标记位置"
		}
		return spec
	default:
		return emptyStateSpec{
			Kind: "chat", Icon: "message-circle", Title: "还没有发言",
			Desc:         "边聊边改，先说第一句吧",
			PrimaryLabel: "写第一句", PrimaryAction: "focus-draft",
		}
	}
}

type emptyStateLayout struct {
	Badge, Icon, Title, Desc, Primary, Secondary tasteRect
}

func emptyStateRects(areaW, areaH int32, spec emptyStateSpec, scale func(int32) int32) emptyStateLayout {
	badgeSide := scale(56)
	iconSide := scale(26)
	if spec.Compact {
		badgeSide = scale(40)
		iconSide = scale(18)
	}
	titleH, descH := scale(24), scale(20)
	btnH, btnGap := scale(30), scale(8)
	hasPrimary := spec.PrimaryLabel != "" && spec.PrimaryAction != ""
	hasSecondary := spec.SecondaryLabel != "" && spec.SecondaryAction != ""
	buttonsH := int32(0)
	if hasPrimary || hasSecondary {
		buttonsH = btnH
	}
	groupH := badgeSide + scale(12) + titleH + scale(4) + descH + buttonsH
	if buttonsH > 0 {
		groupH += scale(12)
	}
	top := int32(float64(areaH)*0.36) - groupH/2
	if top < scale(8) {
		top = scale(8)
	}
	maxL, maxR := scale(8), max(scale(8), areaW-scale(8))
	center := areaW / 2
	badge := tasteRect{center - badgeSide/2, top, center + badgeSide/2, top + badgeSide}
	titleT := badge.B + scale(12)
	title := tasteRect{maxL, titleT, maxR, titleT + titleH}
	desc := tasteRect{maxL, title.B + scale(4), maxR, title.B + scale(4) + descH}
	cursorY := desc.B + scale(12)
	btnWidth := func(label string) int32 {
		w := int32(len([]rune(label)))*scale(13) + scale(28)
		return max(scale(72), min(scale(168), w))
	}
	var primary, secondary tasteRect
	if hasPrimary && hasSecondary {
		pw, sw := btnWidth(spec.PrimaryLabel), btnWidth(spec.SecondaryLabel)
		if pw+btnGap+sw <= areaW-2*scale(12) {
			left := center - (pw+btnGap+sw)/2
			primary = tasteRect{left, cursorY, left + pw, cursorY + btnH}
			secondary = tasteRect{left + pw + btnGap, cursorY, left + pw + btnGap + sw, cursorY + btnH}
		} else {
			primary = tasteRect{center - pw/2, cursorY, center + pw/2, cursorY + btnH}
			secondary = tasteRect{center - sw/2, primary.B + scale(6), center + sw/2, primary.B + scale(6) + btnH}
		}
	} else if hasPrimary {
		pw := btnWidth(spec.PrimaryLabel)
		primary = tasteRect{center - pw/2, cursorY, center + pw/2, cursorY + btnH}
	} else if hasSecondary {
		sw := btnWidth(spec.SecondaryLabel)
		secondary = tasteRect{center - sw/2, cursorY, center + sw/2, cursorY + btnH}
	}
	clampR := func(r tasteRect) tasteRect {
		if r.R <= r.L && r.B > r.T {
			r.R = r.L
		}
		return r
	}
	return emptyStateLayout{badge, iconInBadge(badge, iconSide), clampR(title), clampR(desc), clampR(primary), clampR(secondary)}
}

func iconInBadge(b tasteRect, iconSide int32) tasteRect {
	cx, cy := (b.L+b.R)/2, (b.T+b.B)/2
	return tasteRect{cx - iconSide/2, cy - iconSide/2, cx + iconSide/2, cy + iconSide/2}
}

func emptyStateActionAt(x, y int32, l emptyStateLayout, spec emptyStateSpec) string {
	if spec.PrimaryAction != "" && pointInTasteRect(x, y, l.Primary) {
		return spec.PrimaryAction
	}
	if spec.SecondaryAction != "" && pointInTasteRect(x, y, l.Secondary) {
		return spec.SecondaryAction
	}
	return ""
}

func shiftEmptyLayout(l emptyStateLayout, dx, dy int32) emptyStateLayout {
	sh := func(r tasteRect) tasteRect { return tasteRect{r.L + dx, r.T + dy, r.R + dx, r.B + dy} }
	return emptyStateLayout{sh(l.Badge), sh(l.Icon), sh(l.Title), sh(l.Desc), sh(l.Primary), sh(l.Secondary)}
}

type statusRowActionFlags struct {
	ShowMark, ShowAlign, ShowRecover bool
}

// computeStatusRowActionFlags drives the real controls overlaid on the status row.
// Normal idle bars get a clickable crosshair align action (plus pin on comment roots).
func computeStatusRowActionFlags(in statusInput, tab string, thread int) statusRowActionFlags {
	st := computeStatusBar(in)
	canAlign := in.Joined && !in.Closed && !in.Spectator && st.Kind == "idle"
	return statusRowActionFlags{
		ShowAlign:   canAlign,
		ShowMark:    canAlign && tab == "comments" && thread == 0,
		ShowRecover: st.ShowRecover && !in.Closed,
	}
}

// statusRecoverActionAllowed is the guard shared by retry/resume click handlers.
func statusRecoverActionAllowed(in statusInput) bool {
	return in.Joined && !in.Closed && computeStatusBar(in).ShowRecover
}

func statusRightReserve(showMark, showRecover bool, scale func(int32) int32) int32 {
	w := scale(10)
	if showMark {
		w += scale(28)
	}
	if showRecover {
		w += scale(54)
	}
	if showMark && showRecover {
		w += scale(4)
	}
	return w
}

func statusProgressTextRects(r tasteRect, rightText string, leftReserve, rightReserve int32, measure func(string) int32, scale func(int32) int32) (tasteRect, tasteRect) {
	gap := scale(8)
	rw := int32(0)
	rightRect := tasteRect{r.R, r.T, r.R, r.B}
	if rightText != "" {
		rw = measure(rightText) + scale(4)
		rightRect = tasteRect{max(r.L+leftReserve, r.R-rightReserve-rw), r.T, max(r.L+leftReserve, r.R-rightReserve), r.B}
	}
	leftR := rightRect.R - rw
	if rightText != "" {
		leftR = rightRect.L - gap
	}
	leftRect := tasteRect{r.L + leftReserve, r.T, max(r.L+leftReserve, leftR), r.B}
	return leftRect, rightRect
}

func lobbyStatusBounds(winW int32, joining, busy bool, scale func(int32) int32) (tasteRect, tasteRect) {
	gap := scale(20)
	full := max(scale(40), winW-2*gap)
	submitY := scale(202)
	if joining {
		submitY += scale(78)
	}
	top := submitY + scale(44)
	cancelR := min(winW-gap, gap+full)
	cancel := tasteRect{cancelR - scale(64), top + scale(1), cancelR, top + scale(29)}
	endR := cancelR
	if busy {
		endR = cancel.L - scale(8)
	}
	return tasteRect{gap, top, max(gap, endR), top + scale(30)}, cancel
}
