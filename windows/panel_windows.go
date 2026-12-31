package main

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"math"
	"os"
	"runtime"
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
	lobbyInviteErrID
	fallbackTextID
	fallbackPickID
	fallbackChatID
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
	baselinePending                                                               bool
	me, token, title, status, paused, syncStage, inviteIssue                      string
	issue, stage, tab, notice                                                     string
	spectator                                                                     bool
	transferLoaded, transferTotal, transferETA                                    int
	thread                                                                        int
	point                                                                         map[string]any
	peers, entries, feed, display                                                 []map[string]any
	selected                                                                      []any
	drafts                                                                        map[string]string
	alternatives                                                                  map[string]string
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
	emptySince                                                                    time.Time
	reactionFlags                                                                 map[int]*delayedFlag
	vf                                                                            *vfController
	vfSpread                                                                      int
	vfBounds                                                                      vfRect
	vfHasBounds                                                                   bool
	vfLastStatus                                                                  string
	vfDirty                                                                       bool
	trayAdded, trayHideNoted, ending, systemEnding                                bool
	trayIcon                                                                      uintptr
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
	}{{joinID, "加入房间"}, {createID, "创建房间"}, {submitID, "加入房间"}, {cancelID, "取消"}, {inviteID, "＋"}, {alignID, "对齐画布"}, {commentsID, "评论"}, {chatID, "发言"}, {activityID, "动态"}, {sendID, "发送"}, {leaveID, "离开房间"}, {backID, "返回"}, {markID, "画布选点"}, {reactionID, "表情"}, {retryID, "重试"}, {membersID, "在线成员"}, {historyID, "回复提醒"}, {roomMenuID, "房间菜单"}, {statusID, ""}, {historyCloseID, "收起回复提醒"}, {toastID, "已复制房间令牌"}, {noticeFirstID, ""}, {noticeSecondID, ""}, {noticeThirdID, ""}, {noticeCloseFirstID, "收起这条提醒"}, {noticeCloseSecondID, "收起这条提醒"}, {noticeCloseThirdID, "收起这条提醒"}, {infoActionID, "检查并恢复"}, {infoCloseID, "关闭提示"}, {replyCancelID, "取消"}, {statusAlignID, "对齐画布"}, {fallbackPickID, "画布选点"}, {fallbackChatID, "切到发言"}} {
		p.add(c.id, "BUTTON", c.name, 0x1000b)
	}
	for _, c := range []struct {
		id int
		t  string
	}{{titleID, "Together"}, {nameLabel, "你的名字"}, {tokenLabel, "邀请令牌"}, {onlineCountID, ""}, {historySurfaceID, ""}, {historyTitleID, "回复提醒"}, {lobbyHelpID, ""}, {emptyID, ""}, {infoSurfaceID, ""}, {infoTextID, ""}, {typingID, ""}, {lobbyInviteErrID, ""}, {fallbackTextID, ""}} {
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
		// Mac overlay.placed -> choose(.comments) clears thread & inlineReplyID and focuses composer.
		p.tab = "comments"
		p.thread = 0
		p.replyTarget = 0
		p.point = map[string]any{"x": x, "y": y}
		p.issue = ""
		p.cvs.activeThread(0)
		p.switchDraft()
		p.render(true)
		if h := p.controls[draftID]; h != 0 {
			ui32.NewProc("SetFocus").Call(h)
		}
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
	placeholder := panelComposerPlaceholder(p.tab, p.thread, p.replyTarget)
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
	return panelActivityPromptText(p.peers, p.me)
}

func (p *panel) composerGate() composerGateInput {
	canvasOK := p.cvs != nil && p.cvs.available
	draft := p.drafts[p.key()]
	if h := p.controls[draftID]; h != 0 {
		draft = getText(h)
	}
	return composerGateInput{
		Joined: p.joined, Leaving: p.leaving, Closed: p.closed,
		Spectator: p.spectator, CanvasAvailable: canvasOK,
		Pending: p.pending != nil, HasDraft: strings.TrimSpace(draft) != "",
		Tab: p.tab, Thread: p.thread, ReplyTarget: p.replyTarget,
		PointSet: p.point != nil, SelectionCount: len(p.selected),
	}
}

func (p *panel) fallbackBannerSpec() commentFallbackSpec {
	drafts := p.drafts
	if p.key() == "comments" {
		if h := p.controls[draftID]; h != 0 {
			drafts = map[string]string{}
			for k, v := range p.drafts {
				drafts[k] = v
			}
			drafts["comments"] = getText(h)
		}
	}
	return commentFallbackSpecFor(p.composerGate(), p.stateLoaded, countCommentEntries(p.entries), drafts)
}

// switchToChatKeepingDraft ports Panel.swift switchToChatKeepingDraft:
// copies a non-empty comment draft into an empty chat draft, keeps both keys.
func (p *panel) switchToChatKeepingDraft() {
	if h := p.controls[draftID]; h != 0 && !p.suppress {
		if p.drafts == nil {
			p.drafts = map[string]string{}
		}
		p.drafts[p.key()] = getText(h)
	}
	p.drafts = draftsAfterSwitchToChat(p.drafts)
	p.action(chatID)
}

func (p *panel) focusedNoticeIndex() int {
	focus, _, _ := ui32.NewProc("GetFocus").Call()
	openIDs := make([]uintptr, 3)
	closeIDs := make([]uintptr, 3)
	for i := 0; i < 3; i++ {
		openIDs[i] = p.controls[noticeFirstID+i]
		closeIDs[i] = p.controls[noticeCloseFirstID+i]
	}
	idx := noticeSlotForFocus(focus, openIDs, closeIDs)
	if idx >= 0 && idx >= len(p.inbox.cards()) {
		return -1
	}
	return idx
}

func (p *panel) replyTargetEntry() map[string]any {
	for _, e := range p.entries {
		if num(e, "id") == p.replyTarget {
			return e
		}
	}
	return nil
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
			p.replyTarget = 0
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
	if text == "" || !canPostMessage(p.composerGate()) || p.pending != nil {
		return
	}
	kind, replyTarget := postKindAndTarget(p.tab, p.thread, p.replyTarget)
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
		p.inviteIssue = ""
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
		p.inviteIssue = ""
		p.bridge.send(map[string]any{"op": "start", "mode": mode, "name": name, "transport": "relay", "relayURL": roomOrigin, "token": token, "allowAnyBaseline": true, "allowSpectatorFallback": true})
		p.render(false)
	case cancelID:
		if p.busy {
			p.bridge.send(map[string]any{"op": "cancel"})
		}
	case statusID:
		if p.joined || p.issue != "" || p.inviteIssue != "" {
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
			// Stop follow & share before manual two-point calibration (K3.1 P2-7).
			if p.joined {
				p.vfDispatch(vfMenuItem{Kind: "manual-align"})
			} else {
				p.cvs.calibrate()
			}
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
			if listActivateAction(p.tab, p.thread) == "mark-read" {
				// F15/F16: chat activation marks read without jumping pages.
				p.markThreadRead(id)
				invalidate(p.controls[listID])
			} else if listActivateAction(p.tab, p.thread) == "open-thread" {
				// Keyboard Enter / explicit list activation opens detail like Mac rootRow button.
				p.openThread(id)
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
			if req := str(m, "requestId"); req != "" {
				reactionSentAt[req] = time.Now()
			}
			p.bridge.send(m)
			p.issue = ""
		} else if (p.paused != "" || p.issue != "") && !p.recovering {
			p.recovering = true
			p.recoveryStart = time.Now()
			p.infoOpen = false
			p.bridge.send(map[string]any{"op": "resume"})
		}
	case fallbackPickID:
		fb := p.fallbackBannerSpec()
		if fb.Visible && fb.CanPick && p.cvs != nil && !p.closed && !p.spectator && !p.leaving {
			p.cvs.placeComment()
		}
	case fallbackChatID:
		p.switchToChatKeepingDraft()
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
	if !needsRoomExitConfirm(p.joined, p.owner, p.closed, p.peers, p.me) {
		return true
	}
	msgTitle, body, cancelLabel, okLabel := roomExitPrompt(p.title, otherMembersCount(p.peers, p.me), false)
	body += "\n\n" + okLabel + "：点「确定」；" + cancelLabel + "：点「取消」或按 Esc"
	// MB_OKCANCEL | MB_ICONWARNING | MB_DEFBUTTON2 (0x131): Esc and Enter both cancel (继续协作).
	v, _, _ := ui32.NewProc("MessageBoxW").Call(p.h, addr(ptr(body)), addr(ptr(msgTitle)), 0x131)
	return v == 1
}
func (p *panel) memberMenu() {
	menu, _, _ := ui32.NewProc("CreatePopupMenu").Call()
	defer ui32.NewProc("DestroyMenu").Call(menu)
	if vw := versionMismatchWarning(p.localAffinityVersion(), p.peers, p.me); vw != "" {
		ui32.NewProc("AppendMenuW").Call(menu, 0x1, 0, addr(ptr(strings.ReplaceAll(vw, "&", "&&")))) // MF_GRAYED header
		ui32.NewProc("AppendMenuW").Call(menu, 0x800, 0, 0)                                          // MF_SEPARATOR
	}
	// Snapshot (commandID -> memberID) at menu-open time: presence updates arriving
	// while the menu is open must never shift the clicked member (K3.1 P2-3).
	cmdIDs := map[int]string{}
	for i, person := range p.peers {
		id := str(person, "id")
		if id == "" || id == p.me {
			continue
		}
		text := str(person, "name")
		if ver := peerAffinityVersionText(person["affinityVersion"]); ver != "" {
			text += " · v" + ver
		}
		if activity := str(person, "action"); activity != "" {
			text += "　" + activity
		}
		// 0x8 = MF_CHECKED (mark the member we currently follow).
		flags := uintptr(0)
		if yes(person, "spectator") {
			text += "（围观）"
			flags |= 0x1 // MF_GRAYED
		} else if p.vf != nil {
			if fid, ok := p.vf.following(); ok && fid == id {
				flags |= 0x8
			}
		}
		cmdID := i + 1
		cmdIDs[cmdID] = id
		ui32.NewProc("AppendMenuW").Call(menu, flags, uintptr(cmdID), addr(ptr(strings.ReplaceAll(text, "&", "&&"))))
	}
	if p.vf != nil {
		if _, ok := p.vf.following(); ok {
			ui32.NewProc("AppendMenuW").Call(menu, 0x800, 0, 0)
			ui32.NewProc("AppendMenuW").Call(menu, 0, vfMemberStopFollowID, addr(ptr("退出视角跟随")))
		}
	}
	var button uiRect
	ui32.NewProc("GetWindowRect").Call(p.controls[membersID], addr(&button))
	action, _, _ := ui32.NewProc("TrackPopupMenu").Call(menu, 0x120, signed(button.L), signed(button.B+dpi(8)), 0, p.h, 0)
	if !p.joined || action == 0 {
		return
	}
	if int(action) == vfMemberStopFollowID {
		p.vfDispatch(vfMenuItem{Kind: "stop-follow"})
		return
	}
	if member, ok := cmdIDs[int(action)]; ok {
		if p.vf != nil {
			if fid, ok := p.vf.following(); ok && fid == member {
				p.vfDispatch(vfMenuItem{Kind: "stop-follow"})
				return
			}
		}
		p.vfDispatch(vfMenuItem{Kind: "follow-member", Member: member})
	}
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
		if op == "start" && p.busy && (yes(m, "active") || m["active"] == nil) {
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
		if op == "leave" {
			p.leaving = yes(m, "active")
		}
		if op == "sync" {
			if yes(m, "active") {
				p.syncStage = str(m, "message")
			} else {
				p.syncStage = ""
			}
		}
	case "cancelled":
		p.busy = false
		p.issue = ""
		p.stage = ""
		p.syncStage = ""
		p.transferTotal = 0
		p.transferLoaded = 0
		p.transferETA = 0
	case "joined":
		p.initialAlignment = true
		p.joined = true
		p.stateLoaded = false
		p.baselinePending = true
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
		p.inviteIssue = ""
		p.paused = ""
		p.status = ""
		p.stage = ""
		p.syncStage = ""
		p.replyTarget = 0
		p.spectator = yes(m, "spectator")
		p.pending = nil
		p.failures = map[string]*postIntent{}
		p.errors = map[string]string{}
		p.alternatives = parseAlternatives(m["alternatives"])
		p.inbox = replyInbox{}
		if p.vf != nil {
			p.vf.reset()
		}
		p.vfHasBounds = false
		p.vfSessionFromJoined(m)
		p.reactionFlags = map[int]*delayedFlag{}
		reactionSentAt = map[string]time.Time{}
		p.seen = map[int]int{}
		p.transferTotal = 0
		p.transferLoaded = 0
		p.transferETA = 0
		p.optimisticReactions = map[int]map[string]bool{}
		p.switchDraft()
		p.cvs.update(m)
		p.render(true)
	case "view":
		if p.joined {
			from := str(m, "from")
			view, _ := m["view"].(map[string]any)
			p.vfEnsure().ReceiveRemoteView(from, view)
		}
	case "state":
		p.stateLoaded = true
		if v, ok := vfNumber(m["spread"]); ok {
			p.vfSpread = int(v)
			if r, okB := vfSpreadRect(m["bounds"]); okB {
				p.vfBounds, p.vfHasBounds = r, true
			}
			p.vfEnsure().setSession(p.vfSpread, p.vfBounds, p.vfHasBounds)
		}
		p.vfEnsure().HandleState(m)
		p.peers = objs(m["peers"])
		rawEntries, hasEntries := m["entries"]
		p.feed = objs(m["feed"])
		rows := mergeMacRoomRows(objs(rawEntries), hasEntries, p.feed)
		visibleRoot := 0
		if visible, _, _ := ui32.NewProc("IsWindowVisible").Call(p.h); visible != 0 {
			visibleRoot = p.thread
		}
		snapshot := p.inbox.initialized
		historyCount := len(p.inbox.history)
		p.inbox.receive(rows, p.me, visibleRoot)
		if snapshot {
			known := map[int]bool{}
			for _, e := range p.entries {
				known[num(e, "id")] = true
			}
			for _, e := range rows {
				if !known[num(e, "id")] {
					p.arrivals[num(e, "id")] = time.Now()
				}
			}
		}
		p.entries = rows
		if p.baselinePending && (hasEntries || m["feed"] != nil) {
			seedBaselineSeen(p.seen, rows)
			p.baselinePending = false
		}
		p.noteRead()
		if p.historyOpen && len(p.inbox.history) != historyCount {
			p.historyRows()
		}
		p.selected, _ = m["selection"].([]any)
		p.spectator = yes(m, "spectator")
		p.paused = str(m, "paused")
		if p.spectator {
			p.paused = ""
		}
		p.status = str(m, "status")
		p.syncTitle()
		p.closed = yes(m, "roomClosed")
		p.cvs.update(m)
		if !p.cvs.available {
			p.point = nil
		}
		p.refreshList(false)
		invalidate(p.controls[listID])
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
				atPt, _ := item.msg["at"].(map[string]any)
				if sameCanvasPoint(p.point, atPt) {
					p.point = nil
				}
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
		} else if r := p.reactions[id]; r != nil {
			// Mac Bridge: reaction failure appends failedReactions and never sets global error/issue.
			if target := num(r, "target"); target > 0 && p.optimisticReactions != nil {
				delete(p.optimisticReactions[target], str(r, "text"))
			}
			p.reactionFail = r
			if p.failedReactions == nil {
				p.failedReactions = map[string]map[string]any{}
			}
			p.failedReactions[id] = r
			delete(p.reactions, id)
		} else if str(m, "field") == "invite" {
			// Mac routes field=="invite" to inviteError under token field, not global status bar.
			p.inviteIssue = msg
		} else {
			p.issue = msg
		}
		p.busy = false
		p.recovering = false
		p.leaving = false
		p.stage = ""
		p.syncStage = ""
		p.transferTotal = 0
		p.transferLoaded = 0
		p.transferETA = 0
	case "left", "stopped":
		if p.vf != nil {
			p.vf.reset()
		}
		p.vfHasBounds = false
		p.reactionFlags = nil
		reactionSentAt = map[string]time.Time{}
		p.spectator = false
		p.initialAlignment = false
		p.baselinePending = false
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
		p.inviteIssue = ""
		p.paused = ""
		p.stage = ""
		p.syncStage = ""
		p.notice = ""
		p.token = ""
		p.alternatives = nil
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
			p.issue = "本地连接已退出。请确认 Node.js 22+ 并重新打开面板"
		}
		p.render(true)
	}
	p.refresh()
}
func (p *panel) refresh() {
	if p.initialAlignment && p.joined && !p.spectator && p.cvs != nil && p.cvs.available && p.cvs.findHost() != 0 {
		p.initialAlign()
	}
	st := p.currentStatusBar()
	if winText := statusWindowText(st, p.inviteIssue); winText != p.lastStatus {
		setText(p.controls[statusID], winText)
		p.lastStatus = winText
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
		enabled(p.controls[sendID], sendButtonEnabled(p.composerGate()))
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
		canvasOK := p.cvs != nil && p.cvs.available
		emptyKey := fmt.Sprintf("%s/%d/%v/%v/%v/%d", p.tab, p.thread, p.stateLoaded, p.spectator, canvasOK, len(p.display))
		if emptyKey != p.lastEmptyKey {
			p.lastEmptyKey = emptyKey
			p.emptySince = time.Now()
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
		ll := lobbyLayout(w, p.joining, p.busy, p.inviteIssue != "", dpi)
		place := func(id int, r tasteRect) { loc(id, r.L, r.T, max(dpi(1), r.R-r.L), max(dpi(1), r.B-r.T)) }
		place(titleID, ll.Title)
		if p.hotbox {
			p.text(titleID, "Together · Hotbox v6")
		} else {
			p.text(titleID, "Together")
		}
		send(p.controls[titleID], 0x30, headingFont, 1)
		send(p.controls[onlineCountID], 0x30, smallFont, 1)
		place(joinID, ll.Join)
		place(createID, ll.Create)
		place(nameLabel, ll.NameLabel)
		place(nameID, ll.NameEdit)
		if p.joining {
			place(tokenLabel, ll.TokenLabel)
			place(tokenID, ll.TokenEdit)
		}
		if p.inviteIssue != "" {
			p.text(lobbyInviteErrID, p.inviteIssue)
			place(lobbyInviteErrID, ll.InviteErr)
		}
		help := "创建房间会分享当前文档的副本。把 10 位令牌发给协作者即可。"
		if p.joining {
			help = "打开 Affinity，粘贴令牌后将自动下载并打开房主的文档副本。"
		}
		p.text(lobbyHelpID, help)
		place(lobbyHelpID, ll.Help)
		if p.joining {
			p.text(submitID, "加入房间")
		} else {
			p.text(submitID, "创建房间")
		}
		place(submitID, ll.Submit)
		show(p.controls[submitID], !p.busy)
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
			loc(backID, dpi(8), dpi(96), w-dpi(16), dpi(38))
		} else {
			loc(commentsID, gap, dpi(96), dpi(42), dpi(38))
			loc(chatID, gap+dpi(46), dpi(96), dpi(42), dpi(38))
			loc(activityID, gap+dpi(92), dpi(96), dpi(42), dpi(38))
		}
		bs := computeBottomStack(w, h, p.tab, p.thread, p.replyTarget, p.activityLineText() != "", dpi)
		fb := p.fallbackBannerSpec()
		listBottom := bs.ListBottom
		if fb.Visible {
			fbl := fallbackBannerLayout(w, bs.ListBottom, fb, dpi)
			listBottom = fbl.Box.T - dpi(2)
			move(p.controls[fallbackTextID], fbl.Text.L, fbl.Text.T, max(dpi(1), fbl.Text.R-fbl.Text.L), max(dpi(1), fbl.Text.B-fbl.Text.T))
			p.text(fallbackTextID, fb.Text)
			move(p.controls[fallbackPickID], fbl.Pick.L, fbl.Pick.T, max(dpi(1), fbl.Pick.R-fbl.Pick.L), max(dpi(1), fbl.Pick.B-fbl.Pick.T))
			p.text(fallbackPickID, fb.PickLabel)
			enabled(p.controls[fallbackPickID], fb.CanPick)
			move(p.controls[fallbackChatID], fbl.Chat.L, fbl.Chat.T, max(dpi(1), fbl.Chat.R-fbl.Chat.L), max(dpi(1), fbl.Chat.B-fbl.Chat.T))
			p.text(fallbackChatID, fb.SwitchLabel)
			show(p.controls[fallbackTextID], true)
			show(p.controls[fallbackPickID], true)
			show(p.controls[fallbackChatID], true)
		} else {
			show(p.controls[fallbackTextID], false)
			show(p.controls[fallbackPickID], false)
			show(p.controls[fallbackChatID], false)
		}
		listTop := dpi(134)
		loc(listID, 0, listTop, w, max(dpi(40), listBottom-listTop-dpi(2)))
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
	view := discussionViewFor(p.tab, p.thread, p.entries)
	var key strings.Builder
	canvasOK := p.cvs != nil && p.cvs.available
	fmt.Fprintf(&key, "%s/%d/r%d/%v/%v/%v/", p.tab, p.thread, p.replyTarget, p.stateLoaded, p.spectator, canvasOK)
	for _, e := range view {
		mineSig := ""
		for _, rr := range p.effectiveReactions(e) {
			mineSig += fmt.Sprintf("%s:%d:%v;", str(rr, "emoji"), num(rr, "count"), yes(rr, "mine"))
		}
		unread := p.thread == 0 && ((p.tab == "chat" && str(e, "kind") == "chat") || p.tab == "comments") && p.unread(num(e, "id"))
		fmt.Fprintf(&key, "%d:%s:%s|%s|u%v\n", num(e, "id"), p.rowText(e), p.entrySummary(e), mineSig, unread)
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
	if id == fallbackPickID || id == fallbackChatID {
		fill(dc, r, cRaised)
		fg := cAccentText
		if id == fallbackPickID && d.State&4 != 0 {
			fg = cMuted
		} else if d.State&1 != 0 {
			fg = cInk
		}
		label(dc, getText(d.Window), &r, smallFont, fg, 0x25)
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

func setPerMonitorDPIAware() {
	if proc := ui32.NewProc("SetProcessDpiAwarenessContext"); proc.Find() == nil {
		if ctx, _, _ := proc.Call(^uintptr(3)); ctx != 0 { // DPI_AWARENESS_CONTEXT_PER_MONITOR_AWARE_V2 (-4)
			return
		}
	}
	shcore := syscall.NewLazyDLL("shcore.dll")
	if proc := shcore.NewProc("SetProcessDpiAwareness"); proc.Find() == nil {
		if r, _, _ := proc.Call(2); r == 0 { // PROCESS_PER_MONITOR_DPI_AWARE
			return
		}
	}
	ui32.NewProc("SetProcessDPIAware").Call()
}

func rebuildPanelFonts() {
	del := gdi.NewProc("DeleteObject")
	old := []uintptr{panelFont, panelBoldFont, smallFont, smallBoldFont, microFont, headingFont, titleFont, roomTitleFont}
	panelFont = makeFont(13, 400)
	panelBoldFont = makeFont(13, 600)
	smallFont = makeFont(11, 400)
	smallBoldFont = makeFont(12, 600)
	microFont = makeFont(10, 400)
	headingFont = makeFont(25, 600)
	titleFont = makeFont(15, 600)
	roomTitleFont = makeFont(15, 600)
	for _, f := range old {
		if f != 0 {
			del.Call(f)
		}
	}
	// Re-apply fonts to live controls; keep the per-control roles set in init/render.
	for id, ctrl := range ui.controls {
		if ctrl == 0 {
			continue
		}
		f := panelFont
		switch id {
		case titleID:
			f = headingFont
		case onlineCountID, replyCancelID, typingID:
			f = smallFont
		}
		send(ctrl, 0x30, f, 1)
	}
}

// applyPanelDPIChange mirrors AppKit per-monitor rescaling on WM_DPICHANGED:
// rescale unitScale, rebuild GDI fonts, resize to the OS-suggested rect, re-layout.
func applyPanelDPIChange(h uintptr, rawDPI int32, suggestedRect uintptr) {
	next := normalizeDPI(rawDPI)
	if next != unitScale {
		unitScale = next
		rebuildPanelFonts()
	}
	if suggestedRect != 0 {
		r := (*uiRect)(unsafe.Pointer(suggestedRect))
		ui32.NewProc("SetWindowPos").Call(h, 0, canI(r.L), canI(r.T), canI(r.R-r.L), canI(r.B-r.T), 0x14)
	}
	if ui.controls[submitID] != 0 {
		ui.render(true)
	}
	invalidate(h)
}

func panelProc(h uintptr, msg uint32, w, l uintptr) uintptr {
	switch msg {
	case 0x1a: // WM_SETTINGCHANGE
		ui.readMotionPreference()
	case 0x2e0: // WM_DPICHANGED (HIWORD(wParam)=dpiY, lParam=suggested RECT)
		applyPanelDPIChange(h, int32(int16((w>>16)&0xffff)), l)
		return 0
	case 0x24: // window minimum in physical pixels (Mac window.minSize 310x450)
		mm := (*[10]int32)(unsafe.Pointer(l))
		minW, minH := panelWindowMinLogicalSize()
		mm[6] = dpi(minW)
		mm[7] = dpi(minH)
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
				if id == tokenID && ui.inviteIssue != "" {
					ui.inviteIssue = ""
					ui.render(true)
					return 0
				}
				if !ui.joined {
					ui.issue = ""
				}
				ui.refresh()
			}
			return 0
		}
		if id == listID || id == historyListID {
			if code == 2 && vfShouldDispatchListDblClick(id == listID, id == historyListID) {
				ui.action(id)
			}
			return 0
		}
		if code == 0 && (id >= titleID && id <= statusAlignID || id == fallbackPickID || id == fallbackChatID) {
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
			ui.cvs.reduceMotion = ui.reduceMotion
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
		now := time.Now()
		ui.vfTick(now)
		if animating, changed := ui.advanceReactions(now); animating || changed {
			invalidate(ui.controls[listID])
		}
		if len(ui.display) == 0 && ui.joined && time.Since(ui.emptySince) < 350*time.Millisecond {
			invalidate(ui.controls[listID])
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
			ll := lobbyLayout(c.R, ui.joining, ui.busy, ui.inviteIssue != "", dpi)
			gap := dpi(20)
			fill(dc, uiRect{gap, ll.DividerY, c.R - gap, ll.DividerY + dpi(1)}, dividerBg)
			focus, _, _ := ui32.NewProc("GetFocus").Call()
			drawField := func(ctrl uintptr, r tasteRect) {
				box := uiRect{r.L, r.T, r.R, r.B}
				border := fieldEdge
				bw := dpi(1)
				if focus == ctrl {
					border = accent
					bw = dpi(2) // PanelGeometry RoomField focused lineWidth 2
				}
				roundedBorder(dc, box, inputBg, border, dpi(8), bw)
			}
			drawField(ui.controls[nameID], ll.NameBox)
			if ui.joining {
				drawField(ui.controls[tokenID], ll.TokenBox)
			}
		} else {
			// Divider between room header and tabs/detail bar
			fill(dc, uiRect{0, dpi(94), c.R, dpi(95)}, dividerBg)
			// Divider below tabs/detail bar
			fill(dc, uiRect{0, dpi(133), c.R, dpi(134)}, dividerBg)
			// Bottom stack: divider at list bottom, capsule input, bound-reply chip.
			bs := computeBottomStack(c.R, c.B, ui.tab, ui.thread, ui.replyTarget, ui.activityLineText() != "", dpi)
			listBottom := bs.ListBottom
			fb := ui.fallbackBannerSpec()
			if fb.Visible {
				fbl := fallbackBannerLayout(c.R, bs.ListBottom, fb, dpi)
				listBottom = fbl.Box.T - dpi(2)
				box := uiRect{fbl.Box.L, fbl.Box.T, fbl.Box.R, fbl.Box.B}
				roundedBorder(dc, box, cRaised, cHairline, dpi(10), dpi(1))
			}
			fill(dc, uiRect{0, listBottom, c.R, listBottom + dpi(1)}, dividerBg)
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
					roundedBorder(dc, strip, chipMineBg, cHairline, dpi(10), dpi(1))
					sy := (strip.T + strip.B) / 2
					ir := uiRect{strip.L + dpi(10), sy - dpi(6), strip.L + dpi(22), sy + dpi(6)}
					drawKubaiOr(dc, "corner-up-left", "accent", ir, func() {
						label(dc, "↩", &ir, smallFont, cAccentText, 0x25)
					})
					var target map[string]any
					for _, e := range ui.entries {
						if num(e, "id") == ui.replyTarget {
							target = e
							break
						}
					}
					title, snip := replyBannerLine(str(target, "name"), str(target, "body"))
					rightLimit := max(strip.L+dpi(30), bs.Cancel.L-dpi(4))
					tw := captionWidthWithFont(dc, title, smallBoldFont)
					titleR := uiRect{strip.L + dpi(28), strip.T, min(rightLimit, strip.L+dpi(28)+tw+dpi(4)), strip.B}
					label(dc, title, &titleR, smallBoldFont, cInk, 0x24|0x8000)
					snipR := uiRect{min(titleR.R+dpi(4), rightLimit), strip.T, rightLimit, strip.B}
					if snipR.R > snipR.L {
						label(dc, snip, &snipR, smallFont, cSecondary, 0x24|0x8000)
					}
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
		if l == ui.controls[fallbackTextID] {
			color = cRaised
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
		if l == ui.controls[lobbyInviteErrID] {
			textColor = cCoralInk
		} else if l == ui.controls[statusID] && (ui.issue != "" || ui.errors[ui.key()] != "") {
			textColor = cAccentText
		} else if l == ui.controls[onlineCountID] || l == ui.controls[typingID] {
			textColor = cSecondary
		} else if l == ui.controls[lobbyHelpID] || l == ui.controls[emptyID] {
			textColor = muted
		}
		gdi.NewProc("SetTextColor").Call(w, uintptr(textColor))
		return brush(color)
	case 0x10: // WM_CLOSE
		return ui.handleCloseRequest()
	case 0x11: // WM_QUERYENDSESSION
		return ui.handleQueryEndSession(l)
	case 0x16: // WM_ENDSESSION
		return ui.handleEndSession(w)
	case wmAppTray:
		return ui.handleTrayCallback(l)
	case 2:
		ui.removeTray()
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
	setPerMonitorDPIAware()
	dc, _, _ := ui32.NewProc("GetDC").Call(0)
	v, _, _ := gdi.NewProc("GetDeviceCaps").Call(dc, 88)
	ui32.NewProc("ReleaseDC").Call(0, dc)
	unitScale = normalizeDPI(int32(v))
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
	roomTitleFont = makeFont(15, 600)
	initW, initH := panelWindowInitialLogicalSize()
	ui.h, _, _ = createWnd.Call(0x8, addr(wc.Name), addr(ptr("Affinity Together")), 0x02cf0000, 0x80000000, 0x80000000, signed(dpi(initW)), signed(dpi(initH)), 0, 0, appInstance, 0)
	if ui.h == 0 {
		return
	}
	if proc := ui32.NewProc("GetDpiForWindow"); proc.Find() == nil {
		if winDPI, _, _ := proc.Call(ui.h); winDPI != 0 && normalizeDPI(int32(winDPI)) != unitScale {
			unitScale = normalizeDPI(int32(winDPI))
			rebuildPanelFonts()
		}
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
			f, _, _ := ui32.NewProc("GetFocus").Call()
			imeBusy := f != 0 && imeComposing(f)
			st := escStackState{
				IMEComposing: imeBusy, FocusedNotice: ui.focusedNoticeIndex() >= 0,
				InfoOpen: ui.infoOpen, HistoryOpen: ui.historyOpen,
				ReplyTarget: ui.replyTarget, Thread: ui.thread,
			}
			act := escAction(st)
			switch act {
			case "dismiss-notice":
				idx := ui.focusedNoticeIndex()
				cards := ui.inbox.cards()
				if idx >= 0 && idx < len(cards) {
					ui.inbox.dismiss(cards[idx].id)
					ui.layoutFeedback()
				}
				continue
			case "close-info":
				ui.infoOpen = false
				ui.layoutFeedback()
				continue
			case "close-history":
				ui.historyOpen = false
				ui.layoutFeedback()
				continue
			case "cancel-inline-reply":
				ui.clearInlineReply()
				continue
			case "back-thread":
				ui.action(backID)
				continue
			case "ime-cancel":
				// Deliver Esc straight to the IME/focus window; IsDialogMessageW must not eat it.
				ui32.NewProc("TranslateMessage").Call(addr(&m))
				ui32.NewProc("DispatchMessageW").Call(addr(&m))
				continue
			}
		}
		if m.ID == 0x100 && m.W == 13 {
			f, _, _ := ui32.NewProc("GetFocus").Call()
			if f != 0 && imeComposing(f) {
				ui32.NewProc("TranslateMessage").Call(addr(&m))
				ui32.NewProc("DispatchMessageW").Call(addr(&m))
				continue
			}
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
	ui.bridge.stopWithGrace(ui.bridgeGraceForQuit())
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
