package main

import (
	"fmt"
	"math"
	"strings"
)

// statusInput mirrors the inputs of Mac StatusBarPresentation.make plus lobby state.
type statusInput struct {
	Joined, Ready, Busy, Recovering, Spectator, Closed, Aligned bool
	Leaving, LocalShareActive, StateLoaded                      bool
	PausedStatus, NetStatus, Issue, Stage, SyncStage            string
	AlignHint, PostError, Notice, FollowName, FollowStatus      string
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
	CanCancel            bool
}

func truncateStatusText(s string, maxRunes int) string {
	r := []rune(strings.TrimSpace(s))
	if len(r) <= maxRunes || maxRunes < 2 {
		return string(r)
	}
	return string(r[:maxRunes-1]) + "…"
}

// formatStatusETA ports StatusBarView.swift StatusProgress.etaText for positive
// durations; Windows maps core's null ETA (unmarshalled as 0) to 估算中 mid-transfer.
func formatStatusETA(seconds int) string {
	if seconds <= 0 {
		return "估算中"
	}
	if seconds < 60 {
		return fmt.Sprintf("约 %d 秒", seconds)
	}
	minutes := seconds / 60
	rest := seconds % 60
	if rest == 0 {
		return fmt.Sprintf("约 %d 分", minutes)
	}
	return fmt.Sprintf("约 %d 分 %d 秒", minutes, rest)
}

// formatTransferBytes ports StatusProgress.byteLabel (integer KB division).
func formatTransferBytes(n int) string {
	if n < 0 {
		n = 0
	}
	switch {
	case n >= 1024*1024:
		return fmt.Sprintf("%.1f MB", float64(n)/(1024*1024))
	case n >= 1024:
		return fmt.Sprintf("%d KB", n/1024)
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
		return truncateStatusText(stage, 28)
	}
	return "正在同步"
}

func statusProgressIsAligned(alignment string) bool {
	return strings.Contains(alignment, "已自动识别对齐") ||
		strings.Contains(alignment, "已对齐") ||
		strings.Contains(alignment, "画布尺寸")
}

func statusProgressFraction(loaded, total int) (float64, bool) {
	if total <= 0 {
		return 0, false
	}
	return math.Max(0, math.Min(1, float64(loaded)/float64(total))), true
}

// statusIndeterminateSegment ports StatusProgressCapsule indeterminate bar:
// segmentWidth = min(track, max(min(44, track), track*0.32)), reduceMotion -> centered.
func statusIndeterminateSegment(trackW int32, phase float64, reduceMotion bool, scale func(int32) int32) (segX, segW int32) {
	if trackW <= 0 {
		return 0, 0
	}
	cap44 := scale(44)
	minSeg := cap44
	if trackW < cap44 {
		minSeg = trackW
	}
	segWf := math.Max(float64(minSeg), float64(trackW)*0.32)
	if segWf > float64(trackW) {
		segWf = float64(trackW)
	}
	segW = int32(math.Round(segWf))
	if segW > trackW {
		segW = trackW
	}
	travel := float64(trackW - segW)
	offset := travel * 0.5
	if !reduceMotion {
		phase = math.Max(0, math.Min(1, phase))
		// Mac easeInOut autoreverse: ease each leg of the ping-pong cycle.
		eased := 0.5 - 0.5*math.Cos(math.Pi*phase)
		offset = travel * eased
	}
	return int32(math.Round(offset)), segW
}

// statusIndeterminatePhase maps wall-clock milliseconds onto a 0..1 ping-pong
// cycle (1.1s each direction, matching repeatForever(autoreverses: true)).
func statusIndeterminatePhase(unixMilli int64) float64 {
	const halfPeriod = 1100
	cycle := int64(2 * halfPeriod)
	pos := ((unixMilli % cycle) + cycle) % cycle
	if pos < halfPeriod {
		return float64(pos) / float64(halfPeriod)
	}
	return float64(cycle-pos) / float64(halfPeriod)
}

func computeStatusBar(in statusInput) statusBarState {
	frac, hasFrac := statusProgressFraction(in.TransferLoaded, in.TransferTotal)
	pctText, etaText, byteDetail := "", "", ""
	if hasFrac {
		pctText = fmt.Sprintf("%d%%", int(math.Round(frac*100)))
		if in.TransferLoaded >= in.TransferTotal {
			etaText = "即将完成"
		} else {
			etaText = formatStatusETA(in.TransferETA)
		}
		byteDetail = fmt.Sprintf("%s / %s", formatTransferBytes(in.TransferLoaded), formatTransferBytes(in.TransferTotal))
	}

	if !in.Joined {
		if in.Busy {
			title := "正在准备"
			if strings.TrimSpace(in.Stage) != "" {
				title = statusStageText(in.Stage)
			}
			parts := []string{}
			if byteDetail != "" {
				parts = append(parts, byteDetail)
			}
			if hasFrac && etaText != "" {
				parts = append(parts, etaText)
			}
			detail := title
			if len(parts) > 0 {
				detail = title + " · " + strings.Join(parts, " · ")
			}
			detail += "。可点取消中止。"
			st := statusBarState{
				Kind: "progress", Text: title, Detail: detail, Icon: "loader-circle",
				Indeterminate: true, Progress: -1, CanCancel: true,
			}
			if hasFrac {
				st.Indeterminate = false
				st.Progress = frac
				st.PercentText, st.ETAText = pctText, etaText
			}
			return st
		}
		if strings.TrimSpace(in.Issue) != "" {
			title := emptyStateErrorTitle(in.Issue)
			friendly := title + "，" + emptyStateErrorReassurance(in.Issue)
			return statusBarState{Kind: "issue", Text: friendly, Detail: in.Issue, Icon: "circle-alert"}
		}
		if !in.Ready {
			return statusBarState{Kind: "idle", Text: "正在启动本地协作服务…", Detail: "正在启动本地协作服务，请稍候。", Dot: true}
		}
		return statusBarState{Kind: "idle", Text: "准备就绪", Detail: "输入昵称后即可创建或加入房间。", Dot: true, DotOnline: true}
	}

	// Closed room always wins over stale recovery/progress signals (red line).
	if in.Closed {
		return statusBarState{
			Kind: "issue", Text: "房间已结束",
			Detail: "房主已结束这个房间。已有讨论仍可查看，离开房间后可加入新房间。",
			Icon:   "info",
		}
	}

	// Failed outgoing draft keeps an explicit retry affordance (never on a closed room).
	if strings.TrimSpace(in.PostError) != "" {
		return statusBarState{
			Kind: "issue", Text: "发送未送达 · 点右侧重试", Detail: in.PostError,
			Icon: "circle-alert", ShowRecover: true, RecoverLabel: "重试",
		}
	}

	// StatusBarPresentation.make checks progress before warnings.
	progressTitle := ""
	switch {
	case in.Busy:
		progressTitle = "正在准备"
		if strings.TrimSpace(in.Stage) != "" {
			progressTitle = statusStageText(in.Stage)
		}
	case strings.TrimSpace(in.SyncStage) != "":
		progressTitle = in.SyncStage
	case strings.TrimSpace(in.Stage) != "" && in.PausedStatus == "" && in.Issue == "":
		progressTitle = statusStageText(in.Stage)
	case in.Recovering:
		progressTitle = "正在检查并恢复同步…"
	case strings.Contains(in.AlignHint, "正在对齐") || strings.Contains(in.AlignHint, "依次点两个对角"):
		progressTitle = "正在对齐画布…"
	case !in.StateLoaded:
		progressTitle = "正在读取房间数据…"
	}
	if progressTitle != "" {
		parts := []string{}
		if byteDetail != "" {
			parts = append(parts, byteDetail)
		}
		if hasFrac && etaText != "" {
			parts = append(parts, etaText)
		}
		detail := progressTitle
		if len(parts) > 0 {
			detail = progressTitle + " · " + strings.Join(parts, " · ")
		}
		st := statusBarState{
			Kind: "progress", Text: progressTitle, Detail: detail, Icon: "loader-circle",
			Indeterminate: true, Progress: -1, CanCancel: in.Busy,
		}
		if hasFrac {
			st.Indeterminate = false
			st.Progress = frac
			st.PercentText, st.ETAText = pctText, etaText
		}
		return st
	}

	cleanPause := strings.TrimSpace(in.PausedStatus)
	cleanNet := strings.TrimSpace(in.NetStatus)
	cleanErr := strings.TrimSpace(in.Issue)
	if cleanPause != "" || cleanNet != "" || cleanErr != "" {
		rawParts := []string{}
		for _, s := range []string{cleanPause, cleanNet, cleanErr} {
			if s != "" {
				rawParts = append(rawParts, s)
			}
		}
		friendly := roomErrorTitle(in.Issue)
		showResume := cleanPause != "" || cleanErr != ""
		if cleanPause != "" {
			friendly = "画布同步已暂停"
		} else if cleanNet != "" {
			lower := strings.ToLower(cleanNet)
			if strings.Contains(cleanNet, "断开") || strings.Contains(cleanNet, "重连") || strings.Contains(lower, "offline") {
				friendly = "连接中断，正在重连"
			} else {
				friendly = "网络连接有波动"
			}
		}
		st := statusBarState{
			Kind: "issue", Text: friendly, Detail: strings.Join(rawParts, "\n\n"),
			Icon: "circle-alert", ShowRecover: showResume,
		}
		if showResume {
			st.RecoverLabel = "恢复"
		}
		return st
	}

	if in.Leaving {
		return statusBarState{Kind: "idle", Text: "正在离开房间…", Detail: "正在离开当前房间", Icon: "clock"}
	}
	if in.Spectator {
		return statusBarState{
			Kind: "idle", Text: "仅聊天 · 文档不同",
			Detail: "仅聊天模式未下载或写入对方图层，聊天与回应照常", Icon: "message-circle",
		}
	}
	if strings.TrimSpace(in.FollowName) != "" {
		detail := in.FollowStatus
		if strings.TrimSpace(detail) == "" {
			detail = "正在跟随 " + in.FollowName + " 的画布视角"
		}
		return statusBarState{Kind: "idle", Text: "跟随" + in.FollowName + "中", Detail: detail, Icon: "cursor"}
	}
	if in.LocalShareActive {
		detail := in.FollowStatus
		if strings.TrimSpace(detail) == "" {
			detail = "成员可将画布对齐到你的视角"
		}
		return statusBarState{Kind: "idle", Text: "正在分享本端视角", Detail: detail, Icon: "eye"}
	}
	if strings.TrimSpace(in.FollowStatus) != "" {
		icon := "crosshair"
		if strings.Contains(in.FollowStatus, "未能") || strings.Contains(in.FollowStatus, "无法") {
			icon = "info"
		}
		return statusBarState{Kind: "idle", Text: in.FollowStatus, Detail: in.FollowStatus, Icon: icon}
	}
	if in.Aligned || statusProgressIsAligned(in.AlignHint) {
		detail := in.AlignHint
		if strings.TrimSpace(detail) == "" {
			detail = "画布已对齐"
		}
		return statusBarState{
			Kind: "idle", Text: fmt.Sprintf("已对齐 · %d 人在线", max(0, in.OnlineCount)),
			Detail: detail, Dot: true, DotOnline: true,
		}
	}
	detail := in.AlignHint
	if strings.TrimSpace(detail) == "" {
		detail = "画布尚未对齐"
	}
	return statusBarState{
		Kind: "idle", Text: fmt.Sprintf("已连接 · %d 人在线", max(0, in.OnlineCount)),
		Detail: detail, Dot: true, DotOnline: true,
	}
}

type emptyStateSpec struct {
	Kind                            string
	Icon, Title, Desc               string
	PrimaryLabel, PrimaryAction     string
	SecondaryLabel, SecondaryAction string
	PrimaryEnabled                  bool
	Compact                         bool
}

func emptySearchTitle(query string) string {
	q := strings.TrimSpace(query)
	if q == "" {
		return "暂无可用表情"
	}
	return fmt.Sprintf("没有找到「%s」", truncateStatusText(q, 14))
}

// buildEmptyState ports Panel.swift roots/chat/activities and EmptyStateView copy.
func buildEmptyState(kind, query string, spectator, canvasAvailable bool) emptyStateSpec {
	switch kind {
	case "search-empty":
		spec := emptyStateSpec{Kind: kind, Icon: "search", Title: emptySearchTitle(query), Desc: "换个关键词试试，或清空搜索浏览全部表情", Compact: true}
		if strings.TrimSpace(query) != "" {
			spec.PrimaryLabel, spec.PrimaryAction, spec.PrimaryEnabled = "清空搜索", "clear-search", true
		}
		return spec
	case "activity":
		return emptyStateSpec{
			Kind: kind, Icon: "clock", Title: "暂无动态",
			Desc: "成员的移动、选中和修改会出现在这里",
		}
	case "comments":
		if spectator {
			return emptyStateSpec{
				Kind: "spectator", Icon: "message-circle", Title: "仅聊天 · 未绑定画布",
				Desc:         "仅聊天模式只同步聊天与回应，不同步画布图层。切到「发言」参与讨论，已写的评论草稿会保留。",
				PrimaryLabel: "切到发言", PrimaryAction: "switch-chat", PrimaryEnabled: true,
			}
		}
		canPick := !spectator && canvasAvailable
		spec := emptyStateSpec{
			Kind: kind, Icon: "pin", Title: "还没有评论",
			Desc:         "选一个图层，或点「画布选点」标出位置。",
			PrimaryLabel: "画布选点", PrimaryAction: "place-comment", PrimaryEnabled: canPick,
			SecondaryLabel: "切到发言", SecondaryAction: "switch-chat",
		}
		if !canPick {
			spec.Desc = "画布尚未连接或未就绪，暂时不能选点。可先切到「发言」边聊边看，评论草稿会保留。"
		}
		return spec
	default:
		return emptyStateSpec{
			Kind: "chat", Icon: "message-square", Title: "还没有发言",
			Desc:         "在这块画布下边聊边改，先说第一句吧。",
			PrimaryLabel: "写第一句", PrimaryAction: "focus-draft", PrimaryEnabled: true,
		}
	}
}

// threadReplyTailSpec ports Panel.swift conversation tail (.row EmptyStateView).
func threadReplyTailSpec(replyCount int) emptyStateSpec {
	if replyCount > 0 {
		return emptyStateSpec{}
	}
	return emptyStateSpec{Kind: "row", Title: "还没有回复，在下方写下第一句", Compact: true}
}

type emptyStateLayout struct {
	Badge, Icon, Title, Desc, Primary, Secondary tasteRect
}

// estimateEmptyDescHeight estimates wrapped 12pt description height with 2pt line spacing.
func estimateEmptyDescHeight(desc string, maxW int32, scale func(int32) int32) int32 {
	if strings.TrimSpace(desc) == "" {
		return 0
	}
	avail := max(int32(1), maxW)
	var lineW int32
	lines := int32(1)
	for _, r := range []rune(desc) {
		adv := scale(7)
		if r > 0x2e7f {
			adv = scale(12)
		}
		if lineW+adv > avail && lineW > 0 {
			lines++
			lineW = 0
		}
		lineW += adv
	}
	if lines > 4 {
		lines = 4
	}
	return lines * scale(16)
}

func emptyStateRects(areaW, areaH int32, spec emptyStateSpec, scale func(int32) int32) emptyStateLayout {
	badgeSide := scale(60)
	iconSide := scale(26)
	if spec.Compact {
		badgeSide = scale(40)
		iconSide = scale(18)
	}
	titleH := scale(22)
	descH := estimateEmptyDescHeight(spec.Desc, areaW-scale(40), scale)
	btnH, btnGap := scale(28), scale(12)
	hasPrimary := spec.PrimaryLabel != "" && spec.PrimaryAction != ""
	hasSecondary := spec.SecondaryLabel != "" && spec.SecondaryAction != ""
	hasButtons := hasPrimary || hasSecondary

	groupH := badgeSide + scale(14) + titleH
	if descH > 0 {
		groupH += scale(6) + descH
	}
	if hasButtons {
		groupH += scale(14) + btnH
	}
	top := max(scale(8), (areaH-groupH)/2)
	maxL, maxR := scale(8), max(scale(8), areaW-scale(8))
	center := areaW / 2
	badge := tasteRect{center - badgeSide/2, top, center + badgeSide/2, top + badgeSide}
	titleT := badge.B + scale(14)
	title := tasteRect{maxL, titleT, maxR, titleT + titleH}
	desc := tasteRect{maxL, title.B, maxR, title.B}
	if descH > 0 {
		desc = tasteRect{maxL, title.B + scale(6), maxR, title.B + scale(6) + descH}
	}
	cursorY := desc.B + scale(14)
	btnWidth := func(label string, pad int32) int32 {
		w := int32(len([]rune(label)))*scale(12) + pad*2
		return max(scale(64), min(scale(180), w))
	}
	var primary, secondary tasteRect
	if hasPrimary && hasSecondary {
		pw, sw := btnWidth(spec.PrimaryLabel, scale(14)), btnWidth(spec.SecondaryLabel, scale(8))
		if pw+btnGap+sw <= areaW-2*scale(12) {
			left := center - (pw+btnGap+sw)/2
			primary = tasteRect{left, cursorY, left + pw, cursorY + btnH}
			secondary = tasteRect{left + pw + btnGap, cursorY, left + pw + btnGap + sw, cursorY + btnH}
		} else {
			primary = tasteRect{center - pw/2, cursorY, center + pw/2, cursorY + btnH}
			secondary = tasteRect{center - sw/2, primary.B + scale(6), center + sw/2, primary.B + scale(6) + btnH}
		}
	} else if hasPrimary {
		pw := btnWidth(spec.PrimaryLabel, scale(14))
		primary = tasteRect{center - pw/2, cursorY, center + pw/2, cursorY + btnH}
	} else if hasSecondary {
		sw := btnWidth(spec.SecondaryLabel, scale(8))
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
	if spec.PrimaryAction != "" && spec.PrimaryEnabled && pointInTasteRect(x, y, l.Primary) {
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
	ShowMark, ShowAlign, ShowRecover, ShowCancel bool
}

// computeStatusRowActionFlags drives the real controls overlaid on the status row.
func computeStatusRowActionFlags(in statusInput, tab string, thread int) statusRowActionFlags {
	st := computeStatusBar(in)
	canAlign := in.Joined && !in.Closed && !in.Spectator && !in.Leaving && st.Kind == "idle"
	return statusRowActionFlags{
		ShowAlign:   canAlign,
		ShowMark:    canAlign && tab == "comments" && thread == 0,
		ShowRecover: st.ShowRecover && !in.Closed,
		ShowCancel:  in.Busy && st.Kind == "progress" && st.CanCancel && !in.Closed,
	}
}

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
	l := lobbyLayout(winW, joining, busy, false, scale)
	return l.StatusBar, l.CancelBtn
}
