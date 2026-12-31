package main

import (
	"fmt"
	"sort"
	"strings"
)

// ---- Window & lobby geometry (main.swift + Panel.swift lobby + RoomEntryAction) ----

func panelWindowInitialLogicalSize() (int32, int32) { return 350, 570 }
func panelWindowMinLogicalSize() (int32, int32)     { return 310, 450 }

// normalizeDPI clamps WM_DPICHANGED / GetDpiForWindow readings to the supported
// range (96 = 100%, 480 = 500%); anything outside falls back to 96.
func normalizeDPI(v int32) int32 {
	if v < 96 || v > 480 {
		return 96
	}
	return v
}

type lobbyLayoutRects struct {
	Title, Join, Create             tasteRect
	DividerY                        int32
	NameLabel, NameBox, NameEdit    tasteRect
	TokenLabel, TokenBox, TokenEdit tasteRect
	InviteErr, Help, Submit         tasteRect
	StatusBar, CancelBtn            tasteRect
}

func lobbyLayout(winW int32, joining, busy, inviteErrVisible bool, scale func(int32) int32) lobbyLayoutRects {
	gap := scale(20)
	full := max(scale(40), winW-2*gap)
	l := lobbyLayoutRects{
		Title:     tasteRect{gap, scale(20), gap + full, scale(58)},
		Join:      tasteRect{gap, scale(74), gap + scale(64), scale(106)},
		Create:    tasteRect{gap + scale(84), scale(74), gap + scale(84) + scale(64), scale(106)},
		DividerY:  scale(106),
		NameLabel: tasteRect{gap, scale(120), gap + full, scale(140)},
		NameBox:   tasteRect{gap, scale(148), gap + full, scale(178)},
		NameEdit:  tasteRect{gap + scale(4), scale(152), gap + full - scale(4), scale(174)},
	}
	var helpY int32
	if joining {
		l.TokenLabel = tasteRect{gap, l.NameBox.B + scale(20), gap + full, l.NameBox.B + scale(40)}
		l.TokenBox = tasteRect{gap, l.TokenLabel.B + scale(8), gap + full, l.TokenLabel.B + scale(38)}
		l.TokenEdit = tasteRect{gap + scale(4), l.TokenBox.T + scale(4), gap + full - scale(4), l.TokenBox.T + scale(26)}
		l.InviteErr = tasteRect{gap, l.TokenBox.B + scale(4), gap + full, l.TokenBox.B + scale(28)}
		if inviteErrVisible {
			helpY = l.InviteErr.B + scale(8)
		} else {
			helpY = l.TokenBox.B + scale(20)
		}
	} else {
		helpY = l.NameBox.B + scale(20)
	}
	l.Help = tasteRect{gap, helpY, gap + full, helpY + scale(38)}
	l.Submit = tasteRect{gap, l.Help.B + scale(12), gap + full, l.Help.B + scale(50)}
	cancelW := scale(56)
	cancelL := gap + full - cancelW
	if busy {
		// Mac RoomEntryAction swaps the submit button for StatusProgressCapsule + inline cancel.
		l.StatusBar = tasteRect{gap, l.Submit.T, max(gap+scale(40), cancelL-scale(8)), l.Submit.B}
		l.CancelBtn = tasteRect{cancelL, l.Submit.T, gap + full, l.Submit.B}
		return l
	}
	stTop := l.Submit.B + scale(8)
	l.StatusBar = tasteRect{gap, stTop, gap + full, stTop + scale(28)}
	l.CancelBtn = tasteRect{cancelL, stTop, gap + full, stTop + scale(28)}
	return l
}

// ---- EmptyStateCopy (EmptyStateView.swift) ----

func emptyStateErrorTitle(raw string) string {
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

func roomErrorTitle(raw string) string {
	title := emptyStateErrorTitle(raw)
	if title != "暂时连不上房间" {
		return title
	}
	lower := strings.ToLower(raw)
	if strings.Contains(raw, "断开") || strings.Contains(raw, "重连") || strings.Contains(lower, "offline") {
		return "连接断开了"
	}
	return "操作未完成"
}

func emptyStateErrorReassurance(raw string) string {
	switch emptyStateErrorTitle(raw) {
	case "协作服务未就绪":
		return "需要本机安装 Node.js 22 或更新版本，安装后重新打开面板。"
	case "房间令牌有问题":
		return "核对一下 10 位房间令牌，或让房主重新发一次。"
	case "网络连接不可用":
		return "检查网络或系统代理后重试，本地输入的草稿还在。"
	}
	return "连接恢复后会自动重新同步，本地输入的草稿还在。"
}

// ---- Composer post gate, fallback banner and draft carry (Bridge.swift + Panel.swift) ----

type composerGateInput struct {
	Joined, Leaving, Closed, Spectator, CanvasAvailable bool
	Pending, PointSet, HasDraft                         bool
	Tab                                                 string
	Thread, ReplyTarget, SelectionCount                 int
}

func canPostMessage(in composerGateInput) bool {
	if in.Leaving || in.Closed {
		return false
	}
	if in.Thread == 0 && in.ReplyTarget == 0 && in.Tab == "comments" {
		return !in.Spectator && in.CanvasAvailable && (in.PointSet || in.SelectionCount > 0)
	}
	return in.Joined
}

func sendButtonEnabled(in composerGateInput) bool {
	return canPostMessage(in) && !in.Pending && in.HasDraft
}

func commentNeedsChatFallback(in composerGateInput) bool {
	return in.Thread == 0 && in.ReplyTarget == 0 && in.Tab == "comments" &&
		(in.Spectator || !in.CanvasAvailable || (!in.PointSet && in.SelectionCount == 0))
}

// draftsAfterSwitchToChat ports Bridge.chatDraftsAfterSwitching (copy-only, keeps source draft).
func draftsAfterSwitchToChat(drafts map[string]string) map[string]string {
	next := make(map[string]string, len(drafts)+1)
	for k, v := range drafts {
		next[k] = v
	}
	src := strings.TrimSpace(drafts["comments"])
	if src != "" && strings.TrimSpace(drafts["chat"]) == "" {
		next["chat"] = drafts["comments"]
	}
	return next
}

func switchToChatTitleForDrafts(drafts map[string]string) string {
	hasSrc := strings.TrimSpace(drafts["comments"]) != ""
	targetEmpty := strings.TrimSpace(drafts["chat"]) == ""
	if hasSrc && targetEmpty {
		return "切到发言（带走草稿）"
	}
	if hasSrc && !targetEmpty {
		return "切到发言（保留各自草稿）"
	}
	return "切到发言"
}

type commentFallbackSpec struct {
	Visible     bool
	Text        string
	CanPick     bool
	PickLabel   string
	SwitchLabel string
}

func commentFallbackSpecFor(gate composerGateInput, stateLoaded bool, commentCount int, drafts map[string]string) commentFallbackSpec {
	if !commentNeedsChatFallback(gate) {
		return commentFallbackSpec{}
	}
	// Mac suppresses the composer fallback when the central comment empty card is already showing.
	if gate.Thread == 0 && gate.Tab == "comments" && stateLoaded && commentCount == 0 {
		return commentFallbackSpec{}
	}
	text := "还没有评论点位：可先画布选点，或切到「发言」。"
	if gate.Spectator {
		text = "仅聊天模式不带画布点位；可切到「发言」，评论草稿会保留。"
	}
	return commentFallbackSpec{
		Visible: true, Text: text,
		CanPick:   !gate.Spectator && gate.CanvasAvailable,
		PickLabel: "画布选点", SwitchLabel: switchToChatTitleForDrafts(drafts),
	}
}

type fallbackBannerRects struct{ Box, Text, Pick, Chat tasteRect }

func fallbackBannerLayout(w, listBottom int32, spec commentFallbackSpec, scale func(int32) int32) fallbackBannerRects {
	if !spec.Visible {
		return fallbackBannerRects{}
	}
	h := scale(62)
	box := tasteRect{scale(16), listBottom - h, max(scale(17), w-scale(16)), listBottom}
	text := tasteRect{box.L + scale(10), box.T + scale(5), max(box.L+scale(10), box.R-scale(10)), box.T + scale(29)}
	pickW := scale(72)
	chatW := int32(len([]rune(spec.SwitchLabel)))*scale(11) + scale(16)
	chatW = max(scale(64), min(scale(176), chatW))
	maxChatW := max(int32(0), box.R-scale(8)-(box.L+scale(10)+pickW+scale(12)))
	if chatW > maxChatW {
		chatW = maxChatW
	}
	btnY := box.B - scale(30)
	pick := tasteRect{box.L + scale(10), btnY, box.L + scale(10) + pickW, btnY + scale(24)}
	chatL := pick.R + scale(12)
	chat := tasteRect{chatL, btnY, max(chatL, chatL+chatW), btnY + scale(24)}
	return fallbackBannerRects{box, text, pick, chat}
}

func panelComposerPlaceholder(tab string, thread, replyTarget int) string {
	if thread > 0 || replyTarget > 0 {
		return "写回复…"
	}
	if tab == "comments" {
		return "写评论…"
	}
	return "向房间发言…"
}

func replyBannerLine(author, body string) (string, string) {
	title := "回复"
	if strings.TrimSpace(author) != "" {
		title = "回复 " + strings.TrimSpace(author)
	}
	snippet := strings.Join(strings.Fields(body), " ")
	return title, truncateStatusText(snippet, 48)
}

// ---- Activity prompt line (Bridge.activityPrompt + activityLineText) ----

func parityStr(m map[string]any, k string) string {
	v, _ := m[k].(string)
	return v
}
func parityNum(m map[string]any, k string) int {
	switch v := m[k].(type) {
	case int:
		return v
	case float64:
		return int(v)
	case int64:
		return int(v)
	}
	return 0
}
func parityBool(m map[string]any, k string) bool {
	v, _ := m[k].(bool)
	return v
}

func panelActivityPromptText(peers []map[string]any, selfID string) string {
	for _, p := range peers {
		id := parityStr(p, "id")
		if id == "" || id == selfID || parityBool(p, "actionActive") == false {
			continue
		}
		if parityBool(p, "spectator") || parityBool(p, "relaxed") {
			continue
		}
		action := strings.TrimSpace(parityStr(p, "action"))
		if action == "" {
			continue
		}
		name := strings.TrimSpace(parityStr(p, "name"))
		if name == "" {
			name = "成员"
		}
		if strings.HasPrefix(action, "正在") {
			return name + " " + action
		}
		return name + " 正在操作 · " + action
	}
	return ""
}

// ---- Room exit confirmation (RoomExit.swift + Bridge.needsRoomExitConfirmation) ----

func otherMembersCount(peers []map[string]any, selfID string) int {
	n := 0
	for _, p := range peers {
		if parityStr(p, "id") != selfID {
			n++
		}
	}
	return n
}

func needsRoomExitConfirm(joined, owner, closed bool, peers []map[string]any, selfID string) bool {
	return joined && owner && !closed && otherMembersCount(peers, selfID) > 0
}

func roomExitPrompt(title string, otherMembers int, quit bool) (msgTitle, body, cancelLabel, okLabel string) {
	room := "这个房间"
	if title != "" && title != "<未命名>" {
		room = "「" + title + "」"
	}
	okLabel = "结束房间"
	if quit {
		okLabel = "结束房间并退出"
	}
	return "结束这个协作房间？",
		fmt.Sprintf("还有 %d 位成员在线。结束%s后，他们会断开连接，房间内的评论和发言记录会消失。", max(0, otherMembers), room),
		"继续协作", okLabel
}

// ---- Escape / keyboard priority model ----

type escStackState struct {
	IMEComposing  bool
	PickerOpen    bool
	FocusedNotice bool // focus is inside a visible reply notice card
	InfoOpen      bool
	HistoryOpen   bool
	ReplyTarget   int
	Thread        int
}

func escAction(s escStackState) string {
	if s.IMEComposing {
		return "ime-cancel"
	}
	if s.PickerOpen {
		return "close-picker"
	}
	if s.FocusedNotice {
		return "dismiss-notice"
	}
	if s.HistoryOpen {
		return "close-history"
	}
	if s.InfoOpen {
		return "close-info"
	}
	if s.ReplyTarget > 0 {
		return "cancel-inline-reply"
	}
	if s.Thread > 0 {
		return "back-thread"
	}
	return ""
}

// noticeSlotForFocus maps Win32 focus handles onto the visible notice card index.
func noticeSlotForFocus(focus uintptr, openIDs, closeIDs []uintptr) int {
	if focus == 0 {
		return -1
	}
	for i := 0; i < len(openIDs) && i < len(closeIDs); i++ {
		if openIDs[i] != 0 && focus == openIDs[i] || closeIDs[i] != 0 && focus == closeIDs[i] {
			return i
		}
	}
	return -1
}

// ---- Discussion rows merge, ordering, tail and baseline read seeding ----

func entryReplyRoot(e map[string]any) int {
	if r := parityNum(e, "rootId"); r > 0 {
		return r
	}
	return parityNum(e, "target")
}

func isRoomLevelReaction(e map[string]any) bool {
	if parityStr(e, "kind") != "reaction" {
		return false
	}
	return e["target"] == nil
}

// mergeMacRoomRows ports Bridge.update("state") conversation + feed merge sorted by id.
func mergeMacRoomRows(entries []map[string]any, hasEntries bool, feed []map[string]any) []map[string]any {
	rows := []map[string]any{}
	if hasEntries {
		rows = append(rows, entries...)
		known := map[int]bool{}
		for _, e := range rows {
			known[parityNum(e, "id")] = true
		}
		for _, e := range feed {
			k := parityStr(e, "kind")
			if k != "event" && !isRoomLevelReaction(e) {
				continue
			}
			id := parityNum(e, "id")
			if known[id] {
				continue
			}
			known[id] = true
			rows = append(rows, e)
		}
	} else {
		rows = append(rows, feed...)
	}
	sort.SliceStable(rows, func(i, j int) bool { return parityNum(rows[i], "id") < parityNum(rows[j], "id") })
	return rows
}

func commentRootLatestID(rows []map[string]any, rootID int) int {
	latest := rootID
	for _, e := range rows {
		if parityStr(e, "kind") == "reply" && entryReplyRoot(e) == rootID {
			latest = max(latest, parityNum(e, "id"))
		}
	}
	return latest
}

func countCommentEntries(rows []map[string]any) int {
	n := 0
	for _, e := range rows {
		if parityStr(e, "kind") == "comment" {
			n++
		}
	}
	return n
}

func replyCountForRoot(rows []map[string]any, rootID int) int {
	n := 0
	for _, e := range rows {
		if parityStr(e, "kind") == "reply" && entryReplyRoot(e) == rootID {
			n++
		}
	}
	return n
}

// discussionViewFor ports Panel.swift roots / chat / activities / conversation lists.
func discussionViewFor(tab string, thread int, rows []map[string]any) []map[string]any {
	view := []map[string]any{}
	switch {
	case thread > 0:
		var root map[string]any
		replies := []map[string]any{}
		for _, e := range rows {
			if parityNum(e, "id") == thread {
				root = e
			} else if parityStr(e, "kind") == "reply" && entryReplyRoot(e) == thread {
				replies = append(replies, e)
			}
		}
		if root == nil {
			return []map[string]any{}
		}
		sort.SliceStable(replies, func(i, j int) bool { return parityNum(replies[i], "id") < parityNum(replies[j], "id") })
		return append([]map[string]any{root}, replies...)
	case tab == "activity":
		for _, e := range rows {
			if parityStr(e, "kind") == "event" {
				view = append(view, e)
			}
		}
		sort.SliceStable(view, func(i, j int) bool { return parityNum(view[i], "id") > parityNum(view[j], "id") })
		return view
	case tab == "chat":
		for _, e := range rows {
			if parityStr(e, "kind") == "chat" || isRoomLevelReaction(e) {
				view = append(view, e)
			}
		}
		sort.SliceStable(view, func(i, j int) bool { return parityNum(view[i], "id") < parityNum(view[j], "id") })
		return view
	default:
		for _, e := range rows {
			if parityStr(e, "kind") == "comment" {
				view = append(view, e)
			}
		}
		sort.SliceStable(view, func(i, j int) bool {
			return commentRootLatestID(rows, parityNum(view[i], "id")) > commentRootLatestID(rows, parityNum(view[j], "id"))
		})
		return view
	}
}

// seedBaselineSeen ports Bridge baselinePending: initial room snapshot must not
// light up old chat history with unread dots.
func seedBaselineSeen(seen map[int]int, rows []map[string]any) {
	chatRoots := map[int]bool{}
	for _, e := range rows {
		if parityStr(e, "kind") == "chat" {
			chatRoots[parityNum(e, "id")] = true
		}
	}
	for _, e := range rows {
		root := entryReplyRoot(e)
		if root == 0 {
			root = parityNum(e, "id")
		}
		if chatRoots[root] {
			id := parityNum(e, "id")
			if seen[root] < id {
				seen[root] = id
			}
		}
	}
}

// ---- Canvas comment pin & preview tokens/geometry (CommentPins.swift) ----

func pinSurfaceTokens(active bool) (fill, border uint32) {
	if active {
		return cAccentFill, cHairline
	}
	return cSurface, cHairline
}

func previewSurfaceTokens(selected bool) (fill, border, text, detail uint32) {
	fill = cSurface
	detail = cMuted
	if selected {
		fill = cAccentFill
		detail = cInk
	}
	return fill, cHairline, cInk, detail
}

// previewCardSize ports showPreview width/bodyHeight/size computation.
func previewCardSize(measuredBodyH, replyCount, areaW, areaH int32) (w, h, bodyH int32) {
	w = min(int32(320), max(int32(0), areaW))
	bodyH = max(int32(20), min(int32(60), measuredBodyH))
	extra := int32(84)
	if replyCount > 0 {
		extra = 108
	}
	h = min(areaH, bodyH+extra)
	return
}

type previewTextSlots struct{ Name, Clock, Body, Replies canRectLike }

type canRectLike struct{ L, T, R, B int32 }

func previewTextSlotsFor(w, h, bodyH int32, hasReplies bool, timeW int32) previewTextSlots {
	s := previewTextSlots{
		Name:  canRectLike{12, 40, max(12, w-12-timeW), 60},
		Clock: canRectLike{max(12, w-12-timeW), 40, max(12, w-12), 60},
		Body:  canRectLike{12, 64, max(12, w-12), min(64+bodyH, h-12)},
	}
	if hasReplies {
		s.Body.B = min(s.Body.B, h-44)
		s.Replies = canRectLike{12, h - 28, max(12, w-12), h - 8}
	}
	return s
}

// postKindAndTarget resolves outgoing kind/target from composer binding (Mac Bridge.post).
func postKindAndTarget(tab string, thread, replyTarget int) (string, int) {
	target := thread
	if target == 0 && tab == "comments" {
		target = replyTarget
	}
	if target > 0 {
		return "reply", target
	}
	if tab == "comments" {
		return "comment", 0
	}
	return "chat", 0
}

// sameCanvasPoint compares two normalized canvas points (nil-safe).
func sameCanvasPoint(a, b map[string]any) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	ax, aok := a["x"].(float64)
	bx, bok := b["x"].(float64)
	ay, acok := a["y"].(float64)
	by, bcok := b["y"].(float64)
	if !aok || !bok || !acok || !bcok {
		return false
	}
	return ax == bx && ay == by
}

// listActivateAction maps keyboard Enter / explicit list activation on a row.
func listActivateAction(tab string, thread int) string {
	if tab == "chat" {
		return "mark-read"
	}
	if tab == "comments" && thread == 0 {
		return "open-thread"
	}
	return "none"
}

// parseAlternatives ports Bridge alternatives parsing: array of {name, token}.
func parseAlternatives(raw any) map[string]string {
	out := map[string]string{}
	list, ok := raw.([]any)
	if !ok {
		if direct, ok2 := raw.([]map[string]any); ok2 {
			for _, item := range direct {
				name := strings.TrimSpace(parityStr(item, "name"))
				tok := strings.TrimSpace(parityStr(item, "token"))
				if name != "" && tok != "" {
					out[name] = tok
				}
			}
		}
		return out
	}
	for _, v := range list {
		item, ok := v.(map[string]any)
		if !ok {
			continue
		}
		name := strings.TrimSpace(parityStr(item, "name"))
		tok := strings.TrimSpace(parityStr(item, "token"))
		if name != "" && tok != "" {
			out[name] = tok
		}
	}
	return out
}

// statusWindowText keeps raw invite error available via WM_GETTEXT for a11y/native probes
// while the visual layout renders the inline invite issue under the token field.
func statusWindowText(st statusBarState, inviteIssue string) string {
	if strings.TrimSpace(inviteIssue) != "" {
		return inviteIssue
	}
	return st.Text
}

// peerOverlayVisible ports Bridge overlay peer filter (!me && !spectator && !relaxed).
func peerOverlayVisible(p map[string]any, selfID string) bool {
	id := parityStr(p, "id")
	return id != "" && id != selfID && !parityBool(p, "spectator") && !parityBool(p, "relaxed")
}

func editBoxTagLabel(name string, isEditBox bool) string {
	if isEditBox {
		return name + " 编辑"
	}
	return name
}
