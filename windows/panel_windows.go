package main

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"math"
	"os"
	"runtime"
	"sort"
	"strings"
	"syscall"
	"time"
	"unsafe"
)

// Set by build.mjs from the release Info.plist.
var roomOrigin string
var waitProfile = "entry"
var appVersion = "0.1.0"

const (
	titleID = 100 + iota
	joinID
	createID
	nameLabel
	nameID
	tokenLabel
	tokenID
	submitID
	statusID
	cancelID
	membersID
	inviteID
	alignID
	commentsID
	chatID
	activityID
	listID
	draftID
	sendID
	leaveID
	backID
	markID
	reactionID
	retryID
	onlineCountID
	historyID
	roomMenuID
	historySurfaceID
	historyTitleID
	historyListID
	historyCloseID
	toastID
	lobbyHelpID
	emptyID
	noticeFirstID
	noticeSecondID
	noticeThirdID
	noticeCloseFirstID
	noticeCloseSecondID
	noticeCloseThirdID
	infoSurfaceID
	infoTextID
	infoActionID
	infoCloseID
	replyCancelID
	typingID
	statusAlignID
)

type postIntent struct {
	req, key, text string
	msg            map[string]any
}
type panel struct {
	h                                                                             uintptr
	controls                                                                      map[int]uintptr
	bridge                                                                        coreBridge
	cvs                                                                           *canvas
	ready, joined, joining, busy, leaving, owner, closed, recovering, stateLoaded bool
	me, token, title, status, issue, stage, tab, notice                           string
	spectator                                                                     bool
	transferLoaded, transferTotal, transferETA                                    int
	thread                                                                        int
	point                                                                         map[string]any
	peers, entries, feed, display                                                 []map[string]any
	selected                                                                      []any
	drafts                                                                        map[string]string
	failures                                                                      map[string]*postIntent
	errors                                                                        map[string]string
	pending                                                                       *postIntent
	reactions                                                                     map[string]map[string]any
	optimisticReactions                                                           map[int]map[string]bool
	reactionFail                                                                  map[string]any
	failedReactions                                                               map[string]map[string]any
	wait, noticeUntil, recoveryStart, sentAt, joinedAt                            time.Time
	sendWait, resumeWait                                                          delayedFlag
	lastStatus, lastView                                                          string
	presenceWidth                                                                 int32
	inbox                                                                         replyInbox
	seen                                                                          map[int]int
	arrivals                                                                      map[int]time.Time
	viewports                                                                     map[string]discussionViewport
	historyOpen, infoOpen, noticeSpread                                           bool
	historyIDs                                                                    []int
	initialAlignment                                                              bool
	noticeStarted                                                                 time.Time
	listOriginal                                                                  uintptr
	editOriginals                                                                 map[uintptr]uintptr
	editHints                                                                     map[uintptr]string
	suppress                                                                      bool
	reduceMotion                                                                  bool
	hotbox                                                                        bool
	replyTarget                                                                   int
	lastActivityText                                                              string
	statusLayoutSig, statusDrawSig, lastEmptyKey                                  string
}

var roomTitleFont uintptr

// applyCreamPalette rebinds shared Win32 COLORREF vars to warm-cream tokens.
func applyCreamPalette() {
	bg = cCanvas
	fieldBg = cSurface
	inputBg = cSurface
	fieldEdge = cHairline
	dividerBg = cHairline
	cardBorder = cHairline
	chipBg = cRaised
	chipMineBg = cMineChip
	ink = cInk
	muted = cMuted
	accent = cAccentText
}

func init() { applyCreamPalette() }

var ui = panel{joining: true, tab: "comments", controls: map[int]uintptr{}, drafts: map[string]string{}, failures: map[string]*postIntent{}, errors: map[string]string{}, reactions: map[string]map[string]any{}}

func str(m map[string]any, k string) string { v, _ := m[k].(string); return stripNul(v) }
func num(m map[string]any, k string) int {
	switch v := m[k].(type) {
	case int:
		return v
	case float64:
		return int(v)
	}
	return 0
}
func yes(m map[string]any, k string) bool { v, _ := m[k].(bool); return v }
func objs(v any) []map[string]any {
	list, _ := v.([]any)
	r := make([]map[string]any, 0, len(list))
	for _, e := range list {
		if o, ok := e.(map[string]any); ok {
			r = append(r, o)
		}
	}
	return r
}
func newID() string {
	var b [16]byte
	if _, e := rand.Read(b[:]); e != nil {
		panic(e)
	}
	return hex.EncodeToString(b[:])
}
func (p *panel) add(id int, cls, txt string, style uint32) {
	h, _, _ := createWnd.Call(0, addr(ptr(cls)), addr(ptr(txt)), uintptr(0x40000000|0x04000000|style), 0, 0, 0, 0, p.h, uintptr(id), appInstance, 0)
	p.controls[id] = h
	send(h, 0x30, panelFont, 1)
}
func (p *panel) init() {
	p.wait = time.Now()
	p.readMotionPreference()
	for _, c := range []struct {
		id   int
		name string
	}{{joinID, "加入房间"}, {createID, "创建房间"}, {submitID, "加入房间"}, {cancelID, "取消"}, {inviteID, "＋"}, {alignID, "对齐画布"}, {commentsID, "评论"}, {chatID, "发言"}, {activityID, "动态"}, {sendID, "发送"}, {leaveID, "离开房间"}, {backID, "返回"}, {markID, "画布选点"}, {reactionID, "表情"}, {retryID, "重试"}, {membersID, "在线成员"}, {historyID, "回复提醒"}, {roomMenuID, "房间菜单"}, {statusID, ""}, {historyCloseID, "收起回复提醒"}, {toastID, "已复制房间令牌"}, {noticeFirstID, ""}, {noticeSecondID, ""}, {noticeThirdID, ""}, {noticeCloseFirstID, "收起这条提醒"}, {noticeCloseSecondID, "收起这条提醒"}, {noticeCloseThirdID, "收起这条提醒"}, {infoActionID, "检查并恢复"}, {infoCloseID, "关闭提示"}, {replyCancelID, "取消"}, {statusAlignID, "对齐画布"}} {
		p.add(c.id, "BUTTON", c.name, 0x1000b)
	}
	for _, c := range []struct {
		id int
		t  string
	}{{titleID, "Together"}, {nameLabel, "你的名字"}, {tokenLabel, "邀请令牌"}, {onlineCountID, ""}, {historySurfaceID, ""}, {historyTitleID, "回复提醒"}, {lobbyHelpID, ""}, {emptyID, ""}, {infoSurfaceID, ""}, {infoTextID, ""}, {typingID, ""}} {
		p.add(c.id, "STATIC", c.t, 0x80)
	}
	p.editOriginals = map[uintptr]uintptr{}
	p.editHints = map[uintptr]string{}
	editSubProc := syscall.NewCallback(editPlaceholderProc)
	for _, id := range []int{nameID, tokenID, draftID} {
		p.add(id, "EDIT", "", 0x10080)
		h := p.controls[id]
		send(h, 0xc5, map[int]uintptr{nameID: 32, tokenID: 2048, draftID: 1200}[id], 0)
		send(h, 0xd3, 3, uintptr(dpi(8))|uintptr(dpi(8))<<16)
		orig, _, _ := ui32.NewProc("SetWindowLongPtrW").Call(h, signed(-4), editSubProc)
		p.editOriginals[h] = orig
	}
	setText(p.controls[nameID], os.Getenv("USERNAME"))
	p.setEditHint(nameID, "昵称")
	p.setEditHint(tokenID, "粘贴 10 位房间令牌")
	setText(p.controls[tokenLabel], "邀请令牌")
	p.add(listID, "LISTBOX", "", 0x200000|0x10000|0x1|0x20|0x40|0x100)
	p.add(historyListID, "LISTBOX", "", 0x200000|0x10000|0x1|0x20|0x40|0x100)
	p.listOriginal, _, _ = ui32.NewProc("SetWindowLongPtrW").Call(p.controls[listID], signed(-4), syscall.NewCallback(discussionListProc))
	p.seen = map[int]int{}
	p.arrivals = map[int]time.Time{}
	p.viewports = map[string]discussionViewport{}
	p.failedReactions = map[string]map[string]any{}
	send(p.controls[titleID], 0x30, headingFont, 1)
	send(p.controls[onlineCountID], 0x30, smallFont, 1)
	send(p.controls[replyCancelID], 0x30, smallFont, 1)
	send(p.controls[typingID], 0x30, smallFont, 1)
	p.cvs = newCanvas(p.bridge.send, func(id int) {
		p.openThread(id)
		ui32.NewProc("ShowWindow").Call(p.h, 9)
		ui32.NewProc("SetForegroundWindow").Call(p.h)
	}, func(x, y float64) {
		p.tab = "comments"
		p.thread = 0
		p.point = map[string]any{"x": x, "y": y}
		p.switchDraft()
		p.render(true)
	})
	p.cvs.setPanelWindow(p.h)
	p.bridge.window = p.h
	// Hotbox isolation sets TOGETHER_COPY_FOLDER before bridge.start snapshots env.
	p.hotbox = applyHotboxIsolation()
	if p.hotbox {
		setText(p.h, "Affinity Together Hotbox v6")
	}
	if e := p.bridge.start(); e != nil {
		p.issue = "无法启动协作服务。请完整解压 Together 后重新打开。"
	}
	p.render(true)
	ui32.NewProc("SetTimer").Call(p.h, 1, 40, 0)
}
func (p *panel) readMotionPreference() {
	var animations uint32
	ok, _, _ := ui32.NewProc("SystemParametersInfoW").Call(0x1042, 0, addr(&animations), 0)
	p.reduceMotion = ok != 0 && animations == 0
}
func (p *panel) key() string {
	return draftKeyFor(p.tab, p.thread, p.replyTarget)
}
func (p *panel) setEditHint(id int, hint string) {
	h := p.controls[id]
	if h == 0 {
		return
	}
	if p.editHints == nil {
		p.editHints = map[uintptr]string{}
	}
	p.editHints[h] = hint
	send(h, 0x1501, 1, addr(ptr(hint)))
	invalidate(h)
}
func (p *panel) replyAuthorName() string {
	for _, e := range p.entries {
		if num(e, "id") == p.replyTarget {
			return str(e, "name")
		}
	}
	return ""
}
func (p *panel) switchDraft() {
	p.suppress = true
	setText(p.controls[draftID], p.drafts[p.key()])
	placeholder := composerPlaceholder(p.tab, p.thread, p.replyTarget, p.replyAuthorName())
	p.setEditHint(draftID, placeholder)
	p.suppress = false
}

// bindInlineReply binds the bottom composer to a root comment without opening a
// subpage (F16: thread stays 0), then focuses the draft input.
func (p *panel) bindInlineReply(rootID int) {
	target, _ := inlineReplyBinding(p.tab, p.thread, rootID)
	if target == 0 || p.closed || p.leaving {
		return
	}
	if p.drafts == nil {
		p.drafts = map[string]string{}
	}
	curText := p.drafts[p.key()]
	if edit := p.controls[draftID]; edit != 0 && !p.suppress {
		curText = getText(edit)
	}
	// Save current draft under its OLD key before changing replyTarget.
	applyInlineTarget(p.drafts, p.tab, p.thread, p.replyTarget, target, curText)
	p.replyTarget = target
	p.issue = ""
	p.switchDraft()
	p.render(true)
	if edit := p.controls[draftID]; edit != 0 {
		ui32.NewProc("SetFocus").Call(edit)
		u16, _ := syscall.UTF16FromString(getText(edit))
		n := len(u16) - 1
		send(edit, 0xB1, uintptr(n), uintptr(n)) // EM_SETSEL caret to end
	}
}

func (p *panel) clearInlineReply() {
	if p.replyTarget == 0 {
		return
	}
	// Save inline draft under inline-<id> before restoring normal comments draft.
	if p.drafts == nil {
		p.drafts = map[string]string{}
	}
	curText := p.drafts[p.key()]
	if edit := p.controls[draftID]; edit != 0 && !p.suppress {
		curText = getText(edit)
	}
	applyInlineTarget(p.drafts, p.tab, p.thread, p.replyTarget, 0, curText)
	p.replyTarget = 0
	p.switchDraft()
	p.render(true)
	if edit := p.controls[draftID]; edit != 0 {
		ui32.NewProc("SetFocus").Call(edit)
	}
}

func (p *panel) activityLineText() string {
	if !p.joined || p.closed {
		return ""
	}
	return peerActivityText(p.peers, p.me)
}

func (p *panel) composerTopY(winH int32) int32 {
	return computeComposerTop(winH, p.tab, p.thread, p.replyTarget, p.activityLineText() != "", dpi)
}
func (p *panel) tell(t string) {
	p.notice = t
	p.noticeStarted = time.Now()
	p.noticeUntil = p.noticeStarted.Add(3 * time.Second)
}
func (p *panel) openThread(id int) {
	for _, e := range p.entries {
		if num(e, "id") == id {
			p.saveViewport()
			p.historyOpen = false
			p.thread = id
			if str(e, "kind") == "chat" {
				p.tab = "chat"
			} else {
				p.tab = "comments"
			}
			p.cvs.activeThread(id)
			p.noteRead()
			p.switchDraft()
			p.render(true)
			return
		}
	}
}
func (p *panel) post() {
	key := p.key()
	text := strings.TrimSpace(getText(p.controls[draftID]))
	if !p.joined || p.pending != nil || p.closed || p.leaving || text == "" {
		return
	}
	kind := "chat"
	replyTarget := p.thread
	if replyTarget == 0 && p.tab == "comments" {
		replyTarget = p.replyTarget
	}
	if replyTarget > 0 {
		kind = "reply"
	} else if p.tab == "comments" {
		kind = "comment"
		if len(p.selected) == 0 && p.point == nil {
			p.issue = "请在 Affinity 选中图层，或先在画布选点"
			p.refresh()
			return
		}
	}
	old := p.failures[key]
	if old == nil || old.text != text {
		req := newID()
		m := map[string]any{"op": "say", "kind": kind, "text": text, "requestId": req}
		if replyTarget > 0 {
			m["target"] = replyTarget
		}
		if kind == "comment" && p.point != nil {
			m["at"] = p.point
		}
		old = &postIntent{req, key, text, m}
	}
	p.pending = old
	p.sentAt = time.Now()
	p.issue = ""
	p.bridge.send(old.msg)
	p.refresh()
}
func (p *panel) action(id int) {
	switch id {
	case joinID, createID:
		if p.busy {
			return
		}
		p.joining = id == joinID
		p.issue = ""
		p.render(true)
	case submitID:
		name := strings.TrimSpace(getText(p.controls[nameID]))
		token := strings.TrimSpace(getText(p.controls[tokenID]))
		if !p.ready || p.busy || name == "" || p.joining && token == "" {
			return
		}
		mode := "create"
		if p.joining {
			mode = "join"
		}
		p.wait = time.Now()
		p.stage = "正在准备房间"
		p.busy = true
		p.issue = ""
		p.bridge.send(map[string]any{"op": "start", "mode": mode, "name": name, "transport": "relay", "relayURL": roomOrigin, "token": token, "allowAnyBaseline": true, "allowSpectatorFallback": true})
		p.render(false)
	case cancelID:
		if p.busy {
			p.bridge.send(map[string]any{"op": "cancel"})
		}
	case statusID:
		if p.joined || p.issue != "" {
			p.infoOpen = !p.infoOpen
			p.historyOpen = false
			p.layoutFeedback()
		}
	case infoCloseID:
		p.infoOpen = false
		p.layoutFeedback()
	case infoActionID:
		if statusRecoverActionAllowed(p.statusBarInput()) && !p.recovering {
			p.recovering = true
			p.recoveryStart = time.Now()
			p.bridge.send(map[string]any{"op": "resume"})
		}
	case roomMenuID:
		p.roomMenu()
	case historyID, historyCloseID, historyListID, noticeFirstID, noticeSecondID, noticeThirdID, noticeCloseFirstID, noticeCloseSecondID, noticeCloseThirdID:
		p.notificationAction(id)
	case membersID:
		p.memberMenu()
	case inviteID:
		if clipboard(p.h, p.token) {
			p.tell("已复制房间令牌")
		}
	case alignID, statusAlignID:
		if p.cvs != nil && !p.closed && !p.spectator && !p.leaving {
			p.cvs.calibrate()
		}
	case commentsID, chatID, activityID, backID:
		p.saveViewport()
		p.historyOpen = false
		p.thread = 0
		p.replyTarget = 0
		p.cvs.activeThread(0)
		if id != backID {
			p.tab = map[int]string{commentsID: "comments", chatID: "chat", activityID: "activity"}[id]
		}
		p.issue = ""
		p.switchDraft()
		p.render(true)
	case replyCancelID:
		p.clearInlineReply()
	case sendID:
		p.post()
	case markID:
		if p.cvs != nil && !p.closed && !p.spectator && !p.leaving {
			p.cvs.placeComment()
		}
	case listID:
		i := int(int32(send(p.controls[listID], 0x188, 0, 0)))
		if i >= 0 && i < len(p.display) && p.thread == 0 && p.tab != "activity" {
			id := num(p.display[i], "id")
			if p.tab == "chat" {
				// Clicking a chat message marks it read without jumping (F15/F16).
				p.markThreadRead(id)
				invalidate(p.controls[listID])
			} else {
				// Keyboard/double-click on a comment also only binds inline reply.
				p.bindInlineReply(id)
			}
		}
	case reactionID:
		p.insertEmojiMenu()
	case retryID:
		if !statusRecoverActionAllowed(p.statusBarInput()) {
			return
		}
		if p.errors[p.key()] != "" {
			p.post()
		} else if p.reactionFail != nil {
			m := p.reactionFail
			p.reactionFail = nil
			p.reactions[str(m, "requestId")] = m
			delete(p.failedReactions, str(m, "requestId"))
			p.reactionFail = p.firstReactionFailure()
			p.bridge.send(m)
			p.issue = ""
		} else if (p.status != "" || p.issue != "") && !p.recovering {
			p.recovering = true
			p.recoveryStart = time.Now()
			p.infoOpen = false
			p.bridge.send(map[string]any{"op": "resume"})
		}
	case leaveID:
		if !p.leaving && p.confirmExit() {
			p.leaving = true
			p.wait = time.Now()
			p.bridge.send(map[string]any{"op": "leave"})
			p.refresh()
		}
	}
	p.refresh()
}
func (p *panel) confirmExit() bool {
	if !p.owner || len(p.peers) < 2 || p.closed {
		return true
	}
	v, _, _ := ui32.NewProc("MessageBoxW").Call(p.h, addr(ptr("其他成员仍在协作。结束房间后，此邀请令牌将失效。")), addr(ptr("结束房间？")), 0x124)
	return v == 6
}
func (p *panel) memberMenu() {
	menu, _, _ := ui32.NewProc("CreatePopupMenu").Call()
	defer ui32.NewProc("DestroyMenu").Call(menu)
	if vw := versionMismatchWarning(p.localAffinityVersion(), p.peers, p.me); vw != "" {
		ui32.NewProc("AppendMenuW").Call(menu, 0x1, 0, addr(ptr(strings.ReplaceAll(vw, "&", "&&")))) // MF_GRAYED header
		ui32.NewProc("AppendMenuW").Call(menu, 0x800, 0, 0)                                          // MF_SEPARATOR
	}
	for i, person := range p.peers {
		text := str(person, "name")
		if ver := peerAffinityVersionText(person["affinityVersion"]); ver != "" {
			text += " · v" + ver
		}
		if activity := str(person, "action"); activity != "" {
			text += "　" + activity
		}
		ui32.NewProc("AppendMenuW").Call(menu, 0, uintptr(i+1), addr(ptr(strings.ReplaceAll(text, "&", "&&"))))
	}
	var button uiRect
	ui32.NewProc("GetWindowRect").Call(p.controls[membersID], addr(&button))
	ui32.NewProc("TrackPopupMenu").Call(menu, 0x120, signed(button.L), signed(button.B+dpi(8)), 0, p.h, 0)
}

func (p *panel) layoutPresence() {
	_, _, _, totalLogical := presenceStackMetrics(len(p.peers))
	width := dpi(totalLogical)
	gap, top := dpi(16), dpi(46)
	move(p.controls[membersID], gap, top, max(dpi(1), width), dpi(34))
	show(p.controls[membersID], width > 0)
	inviteL := gap + width
	if width > 0 {
		inviteL += dpi(4)
	}
	move(p.controls[inviteID], inviteL, top, dpi(30), dpi(34))
	show(p.controls[inviteID], true)
	alignL := client(p.h).R - gap - dpi(96)
	onlineL := inviteL + dpi(34)
	onlineW := min(dpi(80), max(dpi(20), alignL-onlineL-dpi(6)))
	if onlineL+onlineW > alignL {
		onlineW = max(dpi(1), alignL-onlineL)
	}
	move(p.controls[onlineCountID], onlineL, top+dpi(6), onlineW, dpi(22))
	show(p.controls[onlineCountID], true)
	p.presenceWidth = width
}

func (p *panel) emojiMenu() {
	target := p.thread
	if i := int(int32(send(p.controls[listID], 0x188, 0, 0))); i >= 0 && i < len(p.display) {
		target = num(p.display[i], "id")
	}
	p.emojiMenuFor(target, p.controls[reactionID])
}
func (p *panel) update(m map[string]any) {
	typ := str(m, "type")
	switch typ {
	case "ready":
		p.ready = true
	case "progress":
		op := str(m, "operation")
		if op == "start" && p.busy {
			p.stage = str(m, "stage")
			if total := num(m, "total"); total > 0 {
				p.transferTotal = total
				p.transferLoaded = num(m, "loaded")
				p.transferETA = num(m, "eta")
			} else {
				p.transferTotal = 0
				p.transferLoaded = 0
				p.transferETA = 0
			}
		} else if op == "start" && !yes(m, "active") {
			p.transferTotal = 0
			p.transferLoaded = 0
			p.transferETA = 0
		}
		if op == "resume" {
			p.recovering = yes(m, "active")
		}
		if op == "sync" {
			if yes(m, "active") {
				p.stage = str(m, "message")
			} else {
				p.stage = ""
			}
		}
	case "cancelled":
		p.busy = false
		p.issue = ""
		p.stage = ""
		p.transferTotal = 0
		p.transferLoaded = 0
		p.transferETA = 0
	case "joined":
		p.initialAlignment = true
		p.joined = true
		p.stateLoaded = false
		p.joinedAt = time.Now()
		p.busy = false
		p.leaving = false
		p.closed = false
		p.infoOpen = false
		p.owner = yes(m, "ownsRoom")
		p.title = str(m, "title")
		p.token = str(m, "token")
		p.me = str(m, "id")
		p.issue = ""
		p.stage = ""
		p.transferTotal = 0
		p.transferLoaded = 0
		p.transferETA = 0
		p.optimisticReactions = map[int]map[string]bool{}
		p.switchDraft()
		p.cvs.update(m)
		p.render(true)
	case "state":
		p.stateLoaded = true
		p.peers = objs(m["peers"])
		incoming := objs(m["entries"])
		visibleRoot := 0
		if visible, _, _ := ui32.NewProc("IsWindowVisible").Call(p.h); visible != 0 {
			visibleRoot = p.thread
		}
		snapshot := p.inbox.initialized
		historyCount := len(p.inbox.history)
		p.inbox.receive(incoming, p.me, visibleRoot)
		if snapshot {
			known := map[int]bool{}
			for _, e := range p.entries {
				known[num(e, "id")] = true
			}
			for _, e := range incoming {
				if !known[num(e, "id")] {
					p.arrivals[num(e, "id")] = time.Now()
				}
			}
		}
		p.entries = incoming
		p.noteRead()
		if p.historyOpen && len(p.inbox.history) != historyCount {
			p.historyRows()
		}
		p.feed = objs(m["feed"])
		p.selected, _ = m["selection"].([]any)
		p.spectator = yes(m, "spectator")
		p.status = str(m, "paused")
		if p.spectator {
			p.status = ""
		}
		p.syncTitle()
		if p.status == "" {
			p.status = str(m, "status")
		}
		p.closed = yes(m, "roomClosed")
		p.cvs.update(m)
		p.refreshList(false)
		invalidate(p.controls[membersID])
		invalidate(p.controls[historyID])
	case "sent":
		id := str(m, "requestId")
		if item := p.pending; item != nil && item.req == id {
			delete(p.failures, item.key)
			delete(p.errors, item.key)
			currentKey := p.key()
			itemKind, itemTarget := "", 0
			if item.msg != nil {
				itemKind = str(item.msg, "kind")
				itemTarget = num(item.msg, "target")
			}
			dec := decideSentCleanup(item.key, itemKind, item.text, itemTarget, currentKey, p.drafts[item.key], p.replyTarget)
			if dec.ClearDraft {
				delete(p.drafts, item.key)
			}
			if dec.ClearInline {
				p.replyTarget = 0
			}
			if dec.ClearPoint {
				p.point = nil
			}
			if dec.SwitchEditor {
				p.switchDraft()
			}
			p.pending = nil
			if waitProfile == "full" {
				p.tell("已发送")
			}
		}
		if r, ok := p.reactions[id]; ok {
			if target := num(r, "target"); target > 0 && p.optimisticReactions != nil {
				delete(p.optimisticReactions[target], str(r, "text"))
			}
		}
		delete(p.reactions, id)
		delete(p.failedReactions, id)
		p.reactionFail = p.firstReactionFailure()
	case "resumed":
		p.recovering = false
		p.issue = ""
		p.infoOpen = false
	case "error":
		msg := str(m, "message")
		id := str(m, "requestId")
		if p.pending != nil && id == p.pending.req {
			p.failures[p.pending.key] = p.pending
			p.errors[p.pending.key] = msg
			p.pending = nil
		} else {
			p.issue = msg
			if r := p.reactions[id]; r != nil {
				if target := num(r, "target"); target > 0 && p.optimisticReactions != nil {
					delete(p.optimisticReactions[target], str(r, "text"))
				}
				p.reactionFail = r
				if p.failedReactions == nil {
					p.failedReactions = map[string]map[string]any{}
				}
				p.failedReactions[id] = r
				delete(p.reactions, id)
			}
		}
		p.busy = false
		p.recovering = false
		p.leaving = false
		p.transferTotal = 0
		p.transferLoaded = 0
		p.transferETA = 0
	case "left", "stopped":
		p.spectator = false
		p.initialAlignment = false
		p.cvs.close()
		p.joined = false
		p.stateLoaded = false
		p.infoOpen = false
		p.transferTotal = 0
		p.transferLoaded = 0
		p.transferETA = 0
		p.optimisticReactions = map[int]map[string]bool{}
		p.busy = false
		p.leaving = false
		p.recovering = false
		p.joining = true
		p.owner = false
		p.closed = false
		p.thread = 0
		p.replyTarget = 0
		p.point = nil
		p.pending = nil
		p.reactionFail = nil
		p.tab = "comments"
		p.issue = ""
		p.stage = ""
		p.notice = ""
		p.token = ""
		p.inbox = replyInbox{}
		p.seen = map[int]int{}
		p.viewports = map[string]discussionViewport{}
		p.arrivals = map[int]time.Time{}
		p.historyOpen = false
		p.historyIDs = nil
		p.peers = nil
		p.entries = nil
		p.feed = nil
		p.display = nil
		p.status = ""
		p.drafts = map[string]string{}
		p.errors = map[string]string{}
		p.failures = map[string]*postIntent{}
		p.reactions = map[string]map[string]any{}
		p.failedReactions = map[string]map[string]any{}
		setText(p.controls[tokenID], "")
		p.switchDraft()
		if typ == "stopped" {
			p.ready = false
			p.issue = "本地协作服务已退出，请重新打开 Together"
		}
		p.render(true)
	}
	p.refresh()
}
func (p *panel) waitText() string {
	age := time.Since(p.wait)
	if !p.joined {
		if p.issue != "" {
			return p.issue
		}
		if p.busy && p.transferTotal > 0 && age >= 300*time.Millisecond {
			s := map[string]string{"sharingDocument": "正在上传房间文档", "downloadingDocument": "正在下载房主文档"}[p.stage]
			if s == "" {
				s = "正在传输协作文档"
			}
			pct := int(math.Round(100 * float64(p.transferLoaded) / float64(max(1, p.transferTotal))))
			eta := "正在估算…"
			if p.transferETA > 0 {
				eta = fmt.Sprintf("约 %d 秒", p.transferETA)
			}
			return fmt.Sprintf("%s %d%% (%s/%s · %s)", s, pct, formatBytes(p.transferLoaded), formatBytes(p.transferTotal), eta)
		}
		if p.busy && age >= time.Second {
			s := map[string]string{"readingDocument": "正在读取 Affinity 文档", "creatingRoom": "正在创建房间", "joiningRoom": "正在核对文档并加入房间", "resolvingInvite": "正在查找房间", "sharingDocument": "正在准备共享文档", "downloadingDocument": "正在下载房主文档", "openingDocument": "正在打开协作文档"}[p.stage]
			if s == "" {
				s = "正在连接房间"
			}
			if age >= 10*time.Second {
				s += "，耗时较长，仍可取消"
			}
			return s
		}
		if !p.ready && age >= 300*time.Millisecond {
			return "正在启动本地协作服务"
		}
		return ""
	}
	if p.leaving && waitProfile == "full" {
		if p.owner {
			return "正在结束房间"
		}
		return "正在离开房间"
	}
	if s := p.errors[p.key()]; s != "" {
		return s
	}
	if p.reactionFail != nil {
		return str(p.reactionFail, "text") + " 回应未送达，请重试"
	}
	if p.issue != "" {
		return p.issue
	}
	if p.recovering {
		return "正在检查文档与房间连接"
	}
	if p.status != "" {
		return p.status
	}
	if p.closed {
		return "房间已结束，请重新加入"
	}
	if p.notice != "已复制房间令牌" && time.Now().Before(p.noticeUntil) {
		return p.notice
	}
	if p.spectator {
		return spectatorStatusText(true)
	}
	if vw := versionMismatchWarning(p.localAffinityVersion(), p.peers, p.me); vw != "" {
		return vw
	}
	if waitProfile == "full" && p.stage != "" {
		return p.stage
	}
	if p.tab == "comments" && p.thread == 0 {
		if p.point != nil {
			return "画布位置"
		}
		if len(p.selected) > 0 {
			return fmt.Sprint(p.selected[0])
		}
		return "选择图层或标记画布"
	}
	return ""
}
func (p *panel) refresh() {
	if p.initialAlignment && p.joined && !p.spectator && p.cvs != nil && p.cvs.available && p.cvs.findHost() != 0 {
		p.initialAlignment = false
		p.cvs.calibrate()
	}
	st := p.currentStatusBar()
	if st.Text != p.lastStatus {
		setText(p.controls[statusID], st.Text)
		p.lastStatus = st.Text
	}
	drawSig := fmt.Sprintf("%+v", st)
	if drawSig != p.statusDrawSig {
		p.statusDrawSig = drawSig
		invalidate(p.controls[statusID])
	}
	if p.joined {
		names := []string{}
		for _, m := range p.peers {
			names = append(names, str(m, "name"))
		}
		count := fmt.Sprintf("%d 人在线", len(names))
		p.text(membersID, count+"　"+strings.Join(names, "、"))
		p.text(onlineCountID, count)
		_, _, _, totalLogical := presenceStackMetrics(len(p.peers))
		if dpi(totalLogical) != p.presenceWidth {
			p.layoutPresence()
		}
		enabled(p.controls[inviteID], p.token != "" && !p.closed && !p.leaving)
		if p.notice == "已复制房间令牌" && time.Now().Before(p.noticeUntil) {
			p.text(inviteID, "✓")
		} else {
			p.text(inviteID, "＋")
		}
		_, ok := p.cvs.status()
		aligned := "对齐画布"
		if ok {
			aligned = "已对齐"
		}
		if p.spectator {
			aligned = "仅聊天"
		} else if p.leaving {
			aligned = "离开中"
		}
		p.text(alignID, aligned)
		enabled(p.controls[alignID], !p.spectator && !p.closed && !p.leaving)
		invalidate(p.controls[alignID])
		active := !p.closed && !p.leaving
		enabled(p.controls[sendID], active && p.pending == nil && strings.TrimSpace(getText(p.controls[draftID])) != "" && (p.tab != "comments" || p.thread > 0 || p.replyTarget > 0 || len(p.selected) > 0 || p.point != nil))
		enabled(p.controls[reactionID], active)
		enabled(p.controls[leaveID], !p.leaving)
		bs := computeBottomStack(client(p.h).R, client(p.h).B, p.tab, p.thread, p.replyTarget, p.activityLineText() != "", dpi)
		p.layoutStatusRowControls(bs.Status)
		p.noteRead()
		actText := p.activityLineText()
		if actText != p.lastActivityText {
			p.lastActivityText = actText
			p.render(true)
			return
		}
		p.layoutFeedback()
		show(p.controls[emptyID], false)
		emptyKey := fmt.Sprintf("%v/%v/%v/%d", p.stateLoaded, p.spectator, p.cvs.available, len(p.display))
		if emptyKey != p.lastEmptyKey {
			p.lastEmptyKey = emptyKey
			invalidate(p.controls[listID])
		}
	} else {
		enabled(p.controls[submitID], p.ready && !p.busy && strings.TrimSpace(getText(p.controls[nameID])) != "" && (!p.joining || strings.TrimSpace(getText(p.controls[tokenID])) != ""))
		enabled(p.controls[nameID], !p.busy)
		enabled(p.controls[tokenID], !p.busy)
		p.layoutLobbyStatus(client(p.h).R)
		if p.busy {
			invalidate(p.controls[submitID])
		}
	}
}
func (p *panel) text(id int, v string) {
	h := p.controls[id]
	if getText(h) != v {
		setText(h, v)
	}
}
func (p *panel) render(force bool) {
	if p.controls[submitID] == 0 {
		return
	}
	c := client(p.h)
	w, h := c.R, c.B
	gap := dpi(16)
	if !p.joined {
		gap = dpi(20)
	}
	full := w - 2*gap
	loc := func(id int, x, y, width, height int32) {
		move(p.controls[id], x, y, width, height)
		show(p.controls[id], true)
	}
	for _, win := range p.controls {
		show(win, false)
	}
	if !p.joined {
		loc(titleID, gap, dpi(20), full, dpi(38))
		if p.hotbox {
			p.text(titleID, "Together · Hotbox v6")
		} else {
			p.text(titleID, "Together")
		}
		send(p.controls[titleID], 0x30, headingFont, 1)
		send(p.controls[onlineCountID], 0x30, smallFont, 1)
		loc(joinID, gap, dpi(74), dpi(64), dpi(32))
		loc(createID, gap+dpi(84), dpi(74), dpi(64), dpi(32))
		loc(nameLabel, gap, dpi(124), full, dpi(20))
		loc(nameID, gap+dpi(4), dpi(154), full-dpi(8), dpi(22))
		y := dpi(202)
		if p.joining {
			loc(tokenLabel, gap, y, full, dpi(20))
			loc(tokenID, gap+dpi(4), y+dpi(30), full-dpi(8), dpi(22))
			y += dpi(78)
		}
		help := "创建房间会分享当前文档的副本。把 10 位令牌发给协作者即可。"
		if p.joining {
			help = "打开 Affinity，粘贴令牌后将自动下载并打开房主的文档副本。"
		}
		p.text(lobbyHelpID, help)
		loc(lobbyHelpID, gap, y, full, dpi(42))
		y += dpi(56)
		if p.joining {
			p.text(submitID, "加入房间")
		} else {
			p.text(submitID, "创建房间")
		}
		loc(submitID, gap, y, full, dpi(34))
		p.layoutLobbyStatus(w)
	} else {
		p.syncTitle()
		tf := roomTitleFont
		if tf == 0 {
			tf = titleFont
		}
		send(p.controls[titleID], 0x30, tf, 1)
		loc(titleID, gap, dpi(12), full-dpi(72), dpi(28))
		loc(historyID, w-gap-dpi(62), dpi(12), dpi(28), dpi(28))
		loc(roomMenuID, w-gap-dpi(30), dpi(12), dpi(28), dpi(28))
		loc(alignID, w-gap-dpi(96), dpi(46), dpi(96), dpi(34))
		p.layoutPresence()
		if p.thread > 0 {
			rootLabel := "评论"
			for _, e := range p.entries {
				if num(e, "id") == p.thread {
					if str(e, "kind") == "chat" {
						rootLabel = "发言回复"
					} else {
						rootLabel = fmt.Sprintf("评论 #%d", p.thread)
						if name := str(e, "layer"); name != "" {
							rootLabel += "  " + name
						}
					}
				}
			}
			p.text(backID, "‹  "+rootLabel)
			loc(backID, dpi(8), dpi(96), w-dpi(16), dpi(36))
		} else {
			loc(commentsID, gap, dpi(96), dpi(36), dpi(34))
			loc(chatID, gap+dpi(44), dpi(96), dpi(36), dpi(34))
			loc(activityID, gap+dpi(88), dpi(96), dpi(36), dpi(34))
		}
		bs := computeBottomStack(w, h, p.tab, p.thread, p.replyTarget, p.activityLineText() != "", dpi)
		listTop := dpi(134)
		loc(listID, 0, listTop, w, max(dpi(40), bs.ListBottom-listTop-dpi(2)))
		show(p.controls[emptyID], false)
		p.layoutStatusRowControls(bs.Status)
		hasActivityRow := bs.Activity.R > bs.Activity.L && !p.historyOpen
		if bs.Activity.R > bs.Activity.L {
			move(p.controls[typingID], bs.Activity.L, bs.Activity.T, bs.Activity.R-bs.Activity.L, bs.Activity.B-bs.Activity.T)
			p.text(typingID, p.activityLineText())
		}
		show(p.controls[typingID], hasActivityRow)
		if bs.ReplyStrip.R > bs.ReplyStrip.L {
			move(p.controls[replyCancelID], bs.Cancel.L, bs.Cancel.T, bs.Cancel.R-bs.Cancel.L, bs.Cancel.B-bs.Cancel.T)
			p.text(replyCancelID, "取消")
		}
		show(p.controls[replyCancelID], bs.ReplyStrip.R > bs.ReplyStrip.L && !p.historyOpen)
		if p.tab != "activity" {
			move(p.controls[reactionID], bs.Composer.Reaction.L, bs.Composer.Reaction.T, bs.Composer.Reaction.R-bs.Composer.Reaction.L, bs.Composer.Reaction.B-bs.Composer.Reaction.T)
			show(p.controls[reactionID], true)
			move(p.controls[draftID], bs.Composer.Edit.L, bs.Composer.Edit.T, max(dpi(8), bs.Composer.Edit.R-bs.Composer.Edit.L), max(dpi(16), bs.Composer.Edit.B-bs.Composer.Edit.T))
			show(p.controls[draftID], true)
			move(p.controls[sendID], bs.Composer.Send.L, bs.Composer.Send.T, bs.Composer.Send.R-bs.Composer.Send.L, bs.Composer.Send.B-bs.Composer.Send.T)
			show(p.controls[sendID], true)
		}
		p.refreshList(force)
	}
	p.refresh()
	invalidate(p.h)
}

func (p *panel) rowText(e map[string]any) string { return str(e, "body") }
func (p *panel) refreshList(force bool) {
	if !p.joined {
		return
	}
	view := []map[string]any{}
	src := p.entries
	if p.tab == "activity" {
		src = p.feed
	}
	var key strings.Builder
	canvasOK := p.cvs != nil && p.cvs.available
	fmt.Fprintf(&key, "%s/%d/r%d/%v/%v/%v/", p.tab, p.thread, p.replyTarget, p.stateLoaded, p.spectator, canvasOK)
	for _, e := range src {
		kind := str(e, "kind")
		match := p.thread > 0 && (num(e, "id") == p.thread || kind == "reply" && num(e, "rootId") == p.thread) || p.thread == 0 && (p.tab == "activity" && kind == "event" || p.tab == "chat" && kind == "chat" || p.tab == "comments" && kind == "comment")
		if match {
			view = append(view, e)
			mineSig := ""
			for _, rr := range p.effectiveReactions(e) {
				mineSig += fmt.Sprintf("%s:%d:%v;", str(rr, "emoji"), num(rr, "count"), yes(rr, "mine"))
			}
			fmt.Fprintf(&key, "%d:%s:%s|%s\n", num(e, "id"), p.rowText(e), p.entrySummary(e), mineSig)
		}
	}
	if p.thread == 0 && p.tab == "comments" {
		latest := func(e map[string]any) int {
			last := num(e, "id")
			for _, entry := range p.entries {
				if num(entry, "rootId") == num(e, "id") {
					last = max(last, num(entry, "id"))
				}
			}
			return last
		}
		sort.SliceStable(view, func(i, j int) bool { return latest(view[i]) > latest(view[j]) })
	}
	if !force && key.String() == p.lastView {
		return
	}
	h := p.controls[listID]
	oldTop := int(send(h, 0x18e, 0, 0))
	oldAnchor := 0
	if oldTop >= 0 && oldTop < len(p.display) {
		oldAnchor = num(p.display[oldTop], "id")
	}
	sel := int(int32(send(h, 0x188, 0, 0)))
	selID := 0
	if sel >= 0 && sel < len(p.display) {
		selID = num(p.display[sel], "id")
	}
	atEnd := true
	if len(p.display) > 0 {
		var last uiRect
		if int32(send(h, 0x198, uintptr(len(p.display)-1), addr(&last))) != -1 {
			atEnd = last.B <= client(h).B+dpi(4)
		}
	}
	send(h, 0xb, 0, 0)
	p.lastView = key.String()
	p.display = view
	send(h, 0x184, 0, 0)
	for i, e := range view {
		send(h, 0x180, 0, addr(ptr(str(e, "name")+"　"+p.rowText(e)+"　"+p.entrySummary(e))))
		if num(e, "id") == selID {
			send(h, 0x186, uintptr(i), 0)
		}
	}
	if force {
		if saved, ok := p.viewports[p.key()]; ok {
			oldTop = saved.top
			atEnd = saved.bottom
			for i, e := range view {
				if num(e, "id") == saved.anchor {
					oldTop = i
					break
				}
			}
		} else {
			oldTop = 0
			atEnd = p.thread > 0 || p.tab == "chat"
		}
	} else if !atEnd && oldAnchor > 0 {
		for i, e := range view {
			if num(e, "id") == oldAnchor {
				oldTop = i
				break
			}
		}
	}
	if atEnd && len(view) > 0 {
		top := len(view) - 1
		height := client(h).B
		for top > 0 {
			height -= int32(send(h, 0x1a1, uintptr(top), 0))
			if height < int32(send(h, 0x1a1, uintptr(top-1), 0)) {
				break
			}
			top--
		}
		send(h, 0x197, uintptr(top), 0)
	} else if oldTop >= 0 {
		send(h, 0x197, uintptr(oldTop), 0)
	}
	send(h, 0xb, 1, 0)
	invalidate(h)
	show(p.controls[emptyID], false)
}
func (p *panel) rowSize(dc uintptr, width int32, e map[string]any) (int32, int32) {
	if p.tab == "comments" {
		leftInset := dpi(55)
		if p.thread > 0 {
			leftInset = dpi(48)
		}
		textWidth := max(dpi(60), width-leftInset-dpi(16))
		measured := uiRect{R: textWidth}
		label(dc, str(e, "body"), &measured, panelFont, ink, 0x10|0x400)
		height := max(dpi(20), measured.B)
		if p.thread == 0 {
			height = min(dpi(60), height)
		}
		return textWidth, height
	}
	if p.tab == "activity" {
		textWidth := max(dpi(60), width-dpi(64))
		measured := uiRect{R: textWidth}
		label(dc, str(e, "body"), &measured, panelFont, ink, 0x10|0x400)
		return textWidth, max(dpi(20), measured.B)
	}
	available := max(dpi(72), width-dpi(48))
	available = min(dpi(316), available)
	textWidth := max(dpi(32), available-dpi(24))
	measured := uiRect{R: textWidth}
	label(dc, str(e, "body"), &measured, panelFont, ink, 0x10|0x400)
	bubbleWidth := min(available, max(dpi(32), measured.R+dpi(24)))
	height := max(dpi(32), measured.B+dpi(16))
	return bubbleWidth, height
}
func (p *panel) drawItem(d *uiDraw) {
	r := d.Box
	dc := d.DC
	id := int(d.ID)
	if p.drawFeedback(d) {
		return
	}
	if id == membersID || id == inviteID {
		fill(dc, r, bg)
		avatarLogical, haloLogical, stepLogical, _ := presenceStackMetrics(len(p.peers))
		side := dpi(avatarLogical)
		top := r.T + (r.B-r.T-side)/2
		if id == membersID {
			for index, person := range p.peers[:min(len(p.peers), 4)] {
				x := r.L + int32(index)*dpi(stepLogical)
				drawSoftAvatar(dc, person, x, top, side, dpi(haloLogical), false, bg)
			}
		} else {
			circleSide := dpi(24)
			ix := r.L + (r.R-r.L-circleSide)/2
			iy := r.T + (r.B-r.T-circleSide)/2
			drawCircle(dc, ix, iy, circleSide, cRaised, cHairline, dpi(1))
			inner := uiRect{ix + dpi(5), iy + dpi(5), ix + circleSide - dpi(5), iy + circleSide - dpi(5)}
			iconName, tint := "plus", "ink"
			if getText(d.Window) == "✓" {
				iconName, tint = "check", "accent"
			}
			drawKubaiOr(dc, iconName, tint, inner, func() {
				symbol := getText(d.Window)
				label(dc, symbol, &inner, panelBoldFont, ink, 0x25)
			})
		}
		return
	}
	if id == listID {
		p.drawDiscussion(d)
		return
	}
	if id == alignID {
		fill(dc, r, bg)
		value := getText(d.Window)
		fg := cAccentText
		if d.State&4 != 0 {
			fg = cMuted
		}
		tw := captionWidthWithFont(dc, value, smallFont)
		groupW := tw + dpi(28)
		startX := max(r.L, r.R-groupW)
		icx, icy := startX+dpi(8), (r.T+r.B)/2
		if d.State&4 != 0 {
			drawKubaiOr(dc, "crosshair", "muted", uiRect{startX, icy - dpi(8), startX + dpi(16), icy + dpi(8)}, func() {
				drawScopeIcon(dc, icx, icy, fg)
			})
		} else {
			drawKubaiOr(dc, "crosshair", "accent", uiRect{startX, icy - dpi(8), startX + dpi(16), icy + dpi(8)}, func() {
				drawScopeIcon(dc, icx, icy, fg)
			})
		}
		textRect := uiRect{startX + dpi(22), r.T, r.R, r.B}
		label(dc, value, &textRect, smallFont, fg, 0x24|0x8000)
		return
	}
	if id == markID {
		fill(dc, r, bg)
		icx, icy := (r.L+r.R)/2, (r.T+r.B)/2
		drawKubaiOr(dc, "pin", "accent", uiRect{icx - dpi(8), icy - dpi(8), icx + dpi(8), icy + dpi(8)}, func() {
			drawScopeIcon(dc, icx, icy, cAccentText)
		})
		return
	}
	if id == statusAlignID {
		fill(dc, r, bg)
		icx, icy := (r.L+r.R)/2, (r.T+r.B)/2
		tint, fg := "accent", cAccentText
		if d.State&4 != 0 {
			tint, fg = "muted", cMuted
		}
		drawKubaiOr(dc, "crosshair", tint, uiRect{icx - dpi(8), icy - dpi(8), icx + dpi(8), icy + dpi(8)}, func() {
			drawScopeIcon(dc, icx, icy, fg)
		})
		return
	}
	if id == reactionID {
		fill(dc, r, bg)
		roundedBorder(dc, r, cCoralSoft, cCoralSoft, dpi(11), dpi(1))
		icx, icy := (r.L+r.R)/2, (r.T+r.B)/2
		drawKubaiOr(dc, "smile", "ink", uiRect{icx - dpi(10), icy - dpi(10), icx + dpi(10), icy + dpi(10)}, func() {
			drawSmileIcon(dc, icx, icy, cCoralInk)
		})
		return
	}
	if id == sendID {
		fill(dc, r, bg)
		dis := d.State&4 != 0
		fillCol := cAccentFill
		if dis {
			fillCol = cRaised
		}
		rounded(dc, r, fillCol, dpi(11))
		spin := p.sendWait.update(p.pending != nil, time.Now())
		icx, icy := (r.L+r.R)/2, (r.T+r.B)/2
		if spin {
			angle := -math.Pi / 2
			if !p.reduceMotion {
				angle += float64(time.Now().UnixMilli()%900) * (2 * math.Pi / 900)
			}
			drawWaitArc(dc, icx, icy, angle, cInk)
		} else {
			tint := "ink"
			if dis {
				tint = "muted"
			}
			drawKubaiOr(dc, "arrow-up", tint, uiRect{icx - dpi(10), icy - dpi(10), icx + dpi(10), icy + dpi(10)}, func() {
				label(dc, "↑", &r, panelBoldFont, fgForSend(dis), 0x25)
			})
		}
		return
	}
	if id == commentsID || id == chatID || id == activityID {
		fill(dc, r, bg)
		selTab := p.thread == 0 && (id == commentsID && p.tab == "comments" || id == chatID && p.tab == "chat" || id == activityID && p.tab == "activity")
		fg, fnt := cSecondary, panelFont
		if selTab {
			fg, fnt = cInk, panelBoldFont
		}
		tr := uiRect{r.L, r.T, r.R, r.B - dpi(4)}
		label(dc, getText(d.Window), &tr, fnt, fg, 0x24|0x8000)
		if selTab {
			barW := min(r.R-r.L, captionWidthWithFont(dc, getText(d.Window), panelBoldFont))
			if barW > dpi(12) {
				rounded(dc, uiRect{r.L, r.B - dpi(5), r.L + barW, r.B - dpi(3)}, cInk, dpi(1))
			}
		}
		return
	}
	if id == backID {
		fill(dc, r, bg)
		chevron := uiRect{r.L + dpi(4), r.T, r.L + dpi(24), r.B}
		label(dc, "‹", &chevron, titleFont, muted, 0x25)
		titleText := strings.TrimPrefix(getText(d.Window), "‹  ")
		parts := strings.SplitN(titleText, "  ", 2)
		headW := captionWidthWithFont(dc, parts[0], panelBoldFont)
		headRect := uiRect{r.L + dpi(28), r.T, min(r.R-dpi(8), r.L+dpi(28)+headW), r.B}
		label(dc, parts[0], &headRect, panelBoldFont, ink, 0x8024)
		if len(parts) == 2 && parts[1] != "" {
			layerRect := uiRect{headRect.R + dpi(8), r.T, r.R - dpi(8), r.B}
			label(dc, parts[1], &layerRect, panelFont, muted, 0x8024)
		}
		return
	}
	fill(dc, r, bg)
	active := id == submitID
	sel := id == joinID && p.joining || id == createID && !p.joining || p.thread == 0 && (id == chatID && p.tab == "chat" || id == commentsID && p.tab == "comments" || id == activityID && p.tab == "activity")
	isTab := id == joinID || id == createID || id == commentsID || id == chatID || id == activityID
	clr, fg := bg, cSecondary
	if active {
		clr = cAccentFill
		fg = cInk
		if d.State&4 != 0 && !p.busy {
			clr = cRaised
			fg = cSecondary
		}
	} else if id == retryID || (!isTab && d.State&1 != 0) {
		clr = cRaised
		fg = cInk
	} else if isTab && d.State&1 != 0 {
		clr = cTint
	}
	if sel {
		clr = cAccentFill
		fg = cInk
	}
	if active || sel || id == retryID || clr != bg {
		radius := dpi(11)
		if sel {
			radius = (r.B - r.T) / 2
		}
		if clr == cRaised {
			roundedBorder(dc, r, clr, cHairline, radius, dpi(1))
		} else {
			rounded(dc, r, clr, radius)
		}
	}
	rr := r
	value := getText(d.Window)
	var spin bool
	if id == submitID && p.busy {
		age := time.Since(p.wait)
		spin = age >= 300*time.Millisecond && age < time.Second && p.transferTotal == 0
	}
	if id == sendID && p.sendWait.update(p.pending != nil, time.Now()) {
		if waitProfile == "full" {
			value = "发送中"
		} else {
			spin = true
		}
	}
	if id == infoActionID && p.resumeWait.update(p.recovering, time.Now()) {
		spin = true
	}
	font := panelFont
	if sel || active {
		font = panelBoldFont
	}
	alignFlags := uint32(0x25)
	if isTab {
		alignFlags = 0x24
	}
	label(dc, value, &rr, font, fg, alignFlags)
	if spin {
		angle := -math.Pi / 2
		if !p.reduceMotion {
			angle += float64(time.Now().UnixMilli()%900) * (2 * math.Pi / 900)
		}
		drawWaitArc(dc, r.R-dpi(16), (r.T+r.B)/2, angle, fg)
	}
}
func fgForSend(dis bool) uint32 {
	if dis {
		return cMuted
	}
	return cInk
}

func panelProc(h uintptr, msg uint32, w, l uintptr) uintptr {
	switch msg {
	case 0x1a: // WM_SETTINGCHANGE
		ui.readMotionPreference()
	case 0x24: // window minimum in physical pixels
		mm := (*[10]int32)(unsafe.Pointer(l))
		mm[6] = dpi(326)
		mm[7] = dpi(490)
		return 0
	case 5:
		if ui.controls[submitID] != 0 {
			ui.render(true)
		}
		return 0
	case 0x111:
		id, code := int(w&65535), int(w>>16)
		if id == draftID || id == tokenID || id == nameID {
			if (code == 0x100 || code == 0x200) && !ui.joined {
				invalidate(h)
				return 0
			}
			if code == 0x300 && ui.cvs != nil && !ui.suppress {
				if id == draftID {
					ui.drafts[ui.key()] = getText(ui.controls[id])
				}
				if !ui.joined {
					ui.issue = ""
				}
				ui.refresh()
			}
			return 0
		}
		if id == listID || id == historyListID {
			if code == 2 {
				ui.action(id)
			}
			return 0
		}
		if code == 0 && id >= titleID && id <= statusAlignID {
			ui.action(id)
			return 0
		}
	case 0x8001:
		for _, m := range ui.bridge.drain() {
			ui.update(m)
		}
		return 0
	case 0x113:
		if ui.cvs != nil {
			ui.cvs.tick()
			ui.refresh()
			for _, started := range ui.arrivals {
				if time.Since(started) < 450*time.Millisecond {
					invalidate(ui.controls[listID])
					break
				}
			}
			if ui.pending != nil || ui.sendWait.visible {
				invalidate(ui.controls[sendID])
			}
			if ui.recovering || ui.resumeWait.visible {
				invalidate(ui.controls[infoActionID])
			}
			if st := ui.currentStatusBar(); st.Kind == "progress" && st.Indeterminate {
				invalidate(ui.controls[statusID])
			}
		}
		return 0
	case 0xf: // WM_PAINT: draw structural dividers and rounded input fields matching Mac
		ps := struct {
			DC              uintptr
			Erase           int32
			Box             uiRect
			Restore, Update int32
			Reserved        [32]byte
		}{}
		dc, _, _ := ui32.NewProc("BeginPaint").Call(h, addr(&ps))
		c := client(h)
		fill(dc, c, bg)
		if !ui.joined {
			gap := dpi(20)
			full := c.R - 2*gap
			fill(dc, uiRect{gap, dpi(106), c.R - gap, dpi(107)}, dividerBg)
			focus, _, _ := ui32.NewProc("GetFocus").Call()
			drawField := func(ctrl uintptr, y int32) {
				box := uiRect{gap, y, gap + full, y + dpi(30)}
				border := fieldEdge
				bw := dpi(1)
				if focus == ctrl {
					border = accent
				}
				roundedBorder(dc, box, inputBg, border, dpi(8), bw)
			}
			drawField(ui.controls[nameID], dpi(150))
			if ui.joining {
				drawField(ui.controls[tokenID], dpi(228))
			}
		} else {
			// Divider between room header and tabs/detail bar
			fill(dc, uiRect{0, dpi(94), c.R, dpi(95)}, dividerBg)
			// Divider below tabs/detail bar
			fill(dc, uiRect{0, dpi(132), c.R, dpi(133)}, dividerBg)
			// Bottom stack: divider at list bottom, capsule input, bound-reply chip.
			bs := computeBottomStack(c.R, c.B, ui.tab, ui.thread, ui.replyTarget, ui.activityLineText() != "", dpi)
			fill(dc, uiRect{0, bs.ListBottom, c.R, bs.ListBottom + dpi(1)}, dividerBg)
			if ui.tab != "activity" {
				cb := bs.Composer.Capsule
				capsule := uiRect{cb.L, cb.T, cb.R, cb.B}
				focus, _, _ := ui32.NewProc("GetFocus").Call()
				edge, bw := cardBorder, dpi(1)
				if focus == ui.controls[draftID] {
					edge = accent
				}
				radius := (capsule.B - capsule.T) / 2
				roundedBorder(dc, capsule, inputBg, edge, radius, bw)
				if bs.ReplyStrip.R > bs.ReplyStrip.L {
					rs := bs.ReplyStrip
					strip := uiRect{rs.L, rs.T, rs.R, rs.B}
					roundedBorder(dc, strip, chipMineBg, accent, (rs.B-rs.T)/2, dpi(1))
					tr := uiRect{bs.ReplyText.L, bs.ReplyText.T, bs.ReplyText.R, bs.ReplyText.B}
					label(dc, replyBoundChipText(ui.replyTarget, ui.replyAuthorName()), &tr, smallFont, accent, 0x24)
				}
			}
		}
		ui32.NewProc("EndPaint").Call(h, addr(&ps))
		return 0
	case 0x2b:
		ui.drawItem((*uiDraw)(unsafe.Pointer(l)))
		return 1
	case 0x2c:
		item := (*uiMeasure)(unsafe.Pointer(l))
		if item.ID == historyListID {
			item.Height = uint32(dpi(68))
			return 1
		}
		if item.ID == listID {
			lh := ui.controls[listID]
			w := max(dpi(200), client(lh).R)
			dc, _, _ := ui32.NewProc("GetDC").Call(lh)
			h := ui.measureListItemHeight(dc, w, int(item.Item))
			ui32.NewProc("ReleaseDC").Call(lh, dc)
			item.Height = uint32(max(dpi(24), h))
			return 1
		}
	case 0x138, 0x133, 0x134:
		color := bg
		if l == ui.controls[historySurfaceID] || l == ui.controls[historyTitleID] || l == ui.controls[infoSurfaceID] || l == ui.controls[infoTextID] || l == ui.controls[historyListID] {
			color = fieldBg
		}
		if msg == 0x133 {
			color = inputBg
		}
		if l == ui.controls[listID] || l == ui.controls[historyListID] {
			if msg == 0x134 {
				gdi.NewProc("SetBkColor").Call(w, uintptr(color))
				gdi.NewProc("SetTextColor").Call(w, uintptr(ink))
				return brush(color)
			}
		}
		gdi.NewProc("SetBkColor").Call(w, uintptr(color))
		textColor := ink
		if l == ui.controls[statusID] && (ui.issue != "" || ui.errors[ui.key()] != "") {
			textColor = cCoralInk
		} else if l == ui.controls[statusID] && ui.spectator {
			textColor = cAccentText
		} else if l == ui.controls[onlineCountID] || l == ui.controls[typingID] {
			textColor = cSecondary
		} else if l == ui.controls[lobbyHelpID] || l == ui.controls[emptyID] {
			textColor = muted
		}
		gdi.NewProc("SetTextColor").Call(w, uintptr(textColor))
		return brush(color)
	case 0x10:
		if ui.joined && !ui.confirmExit() {
			return 0
		}
		ui32.NewProc("DestroyWindow").Call(h)
		return 0
	case 2:
		ui32.NewProc("KillTimer").Call(h, 1)
		if ui.cvs != nil {
			ui.cvs.close()
		}
		ui32.NewProc("PostQuitMessage").Call(0)
		return 0
	}
	v, _, _ := ui32.NewProc("DefWindowProcW").Call(h, uintptr(msg), w, l)
	return v
}
func main() {
	if len(os.Args) > 1 && os.Args[1] == "--version" {
		fmt.Printf("Affinity Together %s (%s)\n", appVersion, waitProfile)
		return
	}
	runtime.LockOSThread()
	ui32.NewProc("SetProcessDPIAware").Call()
	dc, _, _ := ui32.NewProc("GetDC").Call(0)
	v, _, _ := gdi.NewProc("GetDeviceCaps").Call(dc, 88)
	ui32.NewProc("ReleaseDC").Call(0, dc)
	if v >= 96 && v <= 480 {
		unitScale = int32(v)
	}
	appInstance, _, _ = kernel.NewProc("GetModuleHandleW").Call(0)
	cursor, _, _ := ui32.NewProc("LoadCursorW").Call(0, 32512)
	wc := uiClass{Proc: syscall.NewCallback(panelProc), Instance: appInstance, Cursor: cursor, Background: brush(bg), Name: ptr("AffinityTogetherPanel")}
	wc.Size = uint32(unsafe.Sizeof(wc))
	ui32.NewProc("RegisterClassExW").Call(addr(&wc))
	panelFont = makeFont(13, 400)
	panelBoldFont = makeFont(13, 600)
	smallFont = makeFont(11, 400)
	smallBoldFont = makeFont(12, 600)
	microFont = makeFont(10, 400)
	headingFont = makeFont(25, 600)
	titleFont = makeFont(15, 600)
	roomTitleFont = makeFont(17, 600)
	ui.h, _, _ = createWnd.Call(0x8, addr(wc.Name), addr(ptr("Affinity Together")), 0x02cf0000, 0x80000000, 0x80000000, signed(dpi(366)), signed(dpi(610)), 0, 0, appInstance, 0)
	if ui.h == 0 {
		return
	}
	dark := int32(0)
	dwm := syscall.NewLazyDLL("dwmapi.dll").NewProc("DwmSetWindowAttribute")
	if dwm.Find() == nil {
		dwm.Call(ui.h, 20, addr(&dark), 4)
	}
	ui.init()
	show(ui.h, true)
	ui32.NewProc("UpdateWindow").Call(ui.h)
	var m uiMsg
	for {
		v, _, _ := ui32.NewProc("GetMessageW").Call(addr(&m), 0, 0, 0)
		if int32(v) <= 0 {
			break
		}
		// Picker messages bypass main-loop Esc/IsDialogMessageW so its IME/Esc guard runs first.
		if isEmojiPickerWindow(m.Wnd) {
			ui32.NewProc("TranslateMessage").Call(addr(&m))
			ui32.NewProc("DispatchMessageW").Call(addr(&m))
			continue
		}
		if m.ID == 0x100 && m.W == 27 {
			if ui.infoOpen {
				ui.infoOpen = false
				ui.layoutFeedback()
				continue
			}
			if ui.historyOpen {
				ui.historyOpen = false
				ui.layoutFeedback()
				continue
			}
			if ui.replyTarget > 0 {
				ui.clearInlineReply()
				continue
			}
			if ui.thread > 0 {
				ui.action(backID)
				continue
			}
		}
		if m.ID == 0x100 && m.W == 13 {
			f, _, _ := ui32.NewProc("GetFocus").Call()
			if f == ui.controls[draftID] {
				ui.action(sendID)
				continue
			}
			if f == ui.controls[nameID] || f == ui.controls[tokenID] {
				ui.action(submitID)
				continue
			}
			if f == ui.controls[historyListID] {
				ui.notificationAction(historyListID)
				continue
			}
			if f == ui.controls[listID] {
				ui.action(listID)
				continue
			}
		}
		msgRoot, _, _ := ui32.NewProc("GetAncestor").Call(m.Wnd, 2) // GA_ROOT = 2
		if shouldDialogFilterMessage(uintptr(msgRoot), ui.h) {
			is, _, _ := ui32.NewProc("IsDialogMessageW").Call(ui.h, addr(&m))
			if is != 0 {
				continue
			}
		}
		ui32.NewProc("TranslateMessage").Call(addr(&m))
		ui32.NewProc("DispatchMessageW").Call(addr(&m))
	}
	ui.bridge.stop()
}

// applyHotboxIsolation sets TOGETHER_COPY_FOLDER only when Together.exe sits next to
// resources/hotbox-v6. Returns true when hotbox isolation is active for this process.
func applyHotboxIsolation() bool {
	exe, err := os.Executable()
	if err != nil {
		return false
	}
	if detectHotboxCopyFolder(exe, os.Stat) == "" {
		return false
	}
	return os.Setenv("TOGETHER_COPY_FOLDER", hotboxCopyFolder) == nil
}

func (p *panel) localAffinityVersion() string {
	return localVersionFromPeers(p.peers, p.me)
}
