package main

import (
	"fmt"
	"os"
	"strings"
	"testing"
	"time"
)

func parityEntry(id int, author, kind string, root int) map[string]any {
	m := map[string]any{"id": float64(id), "authorId": author, "name": author, "kind": kind, "body": fmt.Sprintf("正文%d", id), "time": float64(id * 1000)}
	if root > 0 {
		m["rootId"] = float64(root)
	}
	return m
}

func TestParityW2WindowAndLobbyLayoutGeometry(t *testing.T) {
	iw, ih := panelWindowInitialLogicalSize()
	mw, mh := panelWindowMinLogicalSize()
	if iw != 350 || ih != 570 || mw != 310 || mh != 450 {
		t.Fatalf("Mac window sizes must be initial 350x570 min 310x450, got %dx%d / %dx%d", iw, ih, mw, mh)
	}
	scales := []func(int32) int32{
		func(v int32) int32 { return v },
		func(v int32) int32 { return v * 3 / 2 },
		func(v int32) int32 { return v * 2 },
	}
	for si, scale := range scales {
		for _, logicalW := range []int32{240, 285, 310, 350, 420} {
			w := scale(logicalW)
			for _, joining := range []bool{false, true} {
				for _, busy := range []bool{false, true} {
					for _, inviteErr := range []bool{false, true} {
						if inviteErr && !joining {
							continue
						}
						l := lobbyLayout(w, joining, busy, inviteErr, scale)
						rects := []tasteRect{l.Title, l.Join, l.Create, l.NameLabel, l.NameBox, l.NameEdit, l.Help}
						if joining {
							rects = append(rects, l.TokenLabel, l.TokenBox, l.TokenEdit)
							if inviteErr {
								rects = append(rects, l.InviteErr)
							}
						}
						for _, r := range rects {
							if r.L < 0 || r.R > w || r.B <= r.T {
								t.Fatalf("scale=%d w=%d lobby rect escaped: %+v", si, logicalW, r)
							}
						}
						if l.Join.B > l.NameLabel.T || l.NameBox.B > l.Help.T || l.Help.B > l.Submit.T {
							t.Fatalf("lobby vertical order overlap: %+v", l)
						}
						if l.TokenBox.B > l.Help.T || (inviteErr && l.InviteErr.B > l.Help.T) {
							t.Fatalf("lobby token/invite error overlaps help: %+v", l)
						}
						if busy {
							if l.StatusBar.R > l.CancelBtn.L || l.CancelBtn.R > w || l.StatusBar.B-l.StatusBar.T < scale(28) {
								t.Fatalf("busy lobby status/cancel overlap or narrow: st=%+v cancel=%+v w=%d", l.StatusBar, l.CancelBtn, w)
							}
							if l.StatusBar.T != l.Submit.T || l.StatusBar.B != l.Submit.B {
								t.Fatalf("busy status capsule must replace submit slot: %+v vs %+v", l.StatusBar, l.Submit)
							}
						} else if l.StatusBar.T < l.Submit.B {
							t.Fatalf("idle lobby status overlaps submit: %+v", l)
						}
					}
				}
			}
		}
	}
}

func TestParityW2EmptyStateErrorCopyAndRoomFallback(t *testing.T) {
	cases := []struct{ raw, lobby, inRoom string }{
		{"ECONNRESET: socket closed", "连接断开了", "连接断开了"},
		{"写入 socket 失败", "连接断开了", "连接断开了"},
		{"本地连接已退出", "连接断开了", "连接断开了"},
		{"request timeout", "连接超时了", "连接超时了"},
		{"同步超时，请稍后", "连接超时了", "连接超时了"},
		{"getaddrinfo ENOTFOUND relay", "网络连接不可用", "网络连接不可用"},
		{"网络连接不可用", "网络连接不可用", "网络连接不可用"},
		{"需要 Node.js 22", "协作服务未就绪", "协作服务未就绪"},
		{"房间不存在或令牌错误", "房间令牌有问题", "房间令牌有问题"},
		{"写入本地临时文件失败", "暂时连不上房间", "操作未完成"},
		{"Affinity 图层写入失败", "暂时连不上房间", "操作未完成"},
		{"peer offline", "暂时连不上房间", "连接断开了"},
		{"连接断开了，正在重连", "暂时连不上房间", "连接断开了"},
	}
	for _, tc := range cases {
		if got := emptyStateErrorTitle(tc.raw); got != tc.lobby {
			t.Errorf("errorTitle(%q) = %q want %q", tc.raw, got, tc.lobby)
		}
		if got := roomErrorTitle(tc.raw); got != tc.inRoom {
			t.Errorf("roomErrorTitle(%q) = %q want %q", tc.raw, got, tc.inRoom)
		}
	}
	if emptyStateErrorReassurance("写入本地临时文件失败") != "连接恢复后会自动重新同步，本地输入的草稿还在。" {
		t.Errorf("unexpected reassurance for fallback: %q", emptyStateErrorReassurance("写入本地临时文件失败"))
	}
	if emptyStateErrorReassurance("需要 Node") != "需要本机安装 Node.js 22 或更新版本，安装后重新打开面板。" {
		t.Fatal("Node reassurance copy mismatch")
	}
	if emptyStateErrorReassurance("令牌错误") != "核对一下 10 位房间令牌，或让房主重新发一次。" {
		t.Fatal("token reassurance copy mismatch")
	}
}

func TestParityW2StatusBarMacMatrixAndClosedRedLine(t *testing.T) {
	closed := computeStatusBar(statusInput{
		Joined: true, Closed: true, StateLoaded: true, Busy: true, Stage: "sharingDocument",
		PostError: "发送失败", PausedStatus: "暂停", NetStatus: "重连", Issue: "timeout", Recovering: true,
		TransferLoaded: 10, TransferTotal: 20,
	})
	if closed.Kind != "issue" || closed.Text != "房间已结束" || closed.ShowRecover || closed.CanCancel || closed.Indeterminate || closed.PercentText != "" {
		t.Fatalf("closed room must suppress all stale progress/recover state: %+v", closed)
	}
	if statusRecoverActionAllowed(statusInput{Joined: true, Closed: true, PausedStatus: "暂停"}) {
		t.Fatal("closed room must never allow recover action")
	}
	netReconn := computeStatusBar(statusInput{Joined: true, StateLoaded: true, NetStatus: "offline: socket 断开"})
	if netReconn.Kind != "issue" || netReconn.Text != "连接中断，正在重连" || netReconn.ShowRecover || netReconn.RecoverLabel != "" {
		t.Fatalf("net reconnect warning must not offer stale resume: %+v", netReconn)
	}
	netFlap := computeStatusBar(statusInput{Joined: true, StateLoaded: true, NetStatus: "latency spike"})
	if netFlap.Text != "网络连接有波动" || netFlap.ShowRecover {
		t.Fatalf("net fluctuation mapping wrong: %+v", netFlap)
	}
	pause := computeStatusBar(statusInput{Joined: true, StateLoaded: true, PausedStatus: "房主暂停"})
	if pause.Text != "画布同步已暂停" || !pause.ShowRecover || pause.RecoverLabel != "恢复" {
		t.Fatalf("pause must offer resume: %+v", pause)
	}
	leaving := computeStatusBar(statusInput{Joined: true, StateLoaded: true, Leaving: true})
	if leaving.Text != "正在离开房间…" || leaving.Icon != "clock" || leaving.ShowRecover {
		t.Fatalf("leaving status wrong: %+v", leaving)
	}
	if computeStatusRowActionFlags(statusInput{Joined: true, StateLoaded: true, Leaving: true}, "chat", 0).ShowAlign {
		t.Fatal("leaving must not expose active align")
	}
	spec := computeStatusBar(statusInput{Joined: true, StateLoaded: true, Spectator: true})
	if spec.Text != "仅聊天 · 文档不同" || spec.Icon != "message-circle" || spec.Detail != "仅聊天模式未下载或写入对方图层，聊天与回应照常" {
		t.Fatalf("spectator status wrong: %+v", spec)
	}
	follow := computeStatusBar(statusInput{Joined: true, StateLoaded: true, FollowName: "林青", FollowStatus: "正在跟随成员视角"})
	if follow.Text != "跟随林青中" || follow.Icon != "cursor" {
		t.Fatalf("follow status wrong: %+v", follow)
	}
	share := computeStatusBar(statusInput{Joined: true, StateLoaded: true, LocalShareActive: true})
	if share.Text != "正在分享本端视角" || share.Icon != "eye" {
		t.Fatalf("share status wrong: %+v", share)
	}
	failFollow := computeStatusBar(statusInput{Joined: true, StateLoaded: true, FollowStatus: "未能开始跟随，请确认 Affinity 在前台"})
	if failFollow.Icon != "info" {
		t.Fatalf("failed follow status must use info icon: %+v", failFollow)
	}
	okFollow := computeStatusBar(statusInput{Joined: true, StateLoaded: true, FollowStatus: "已暂停跟随：Affinity 不在前台"})
	if okFollow.Icon != "crosshair" {
		t.Fatalf("non-error follow status must use crosshair icon: %+v", okFollow)
	}
	for _, st := range []statusBarState{follow, share, failFollow, okFollow, spec, leaving} {
		if !isKubaiIconName(st.Icon) {
			t.Fatalf("status icon %q not in Kubai set", st.Icon)
		}
	}
	if st := computeStatusBar(statusInput{Joined: true, StateLoaded: false}); st.Kind != "progress" || st.Text != "正在读取房间数据…" || !st.Indeterminate {
		t.Fatalf("state loading progress wrong: %+v", st)
	}
	if st := computeStatusBar(statusInput{Joined: true, StateLoaded: true, Recovering: true}); st.Text != "正在检查并恢复同步…" || st.CanCancel {
		t.Fatalf("recovering progress wrong: %+v", st)
	}
	if st := computeStatusBar(statusInput{Joined: true, StateLoaded: true, AlignHint: "请依次点两个对角"}); st.Kind != "progress" || st.Text != "正在对齐画布…" {
		t.Fatalf("align progress wrong: %+v", st)
	}
	base := statusInput{Joined: true, StateLoaded: true, OnlineCount: 4, Aligned: true}
	if st := computeStatusBar(base); st.Text != "已对齐 · 4 人在线" || !st.Dot || !st.DotOnline {
		t.Fatalf("aligned online status wrong: %+v", st)
	}
	if !statusProgressIsAligned("已自动识别对齐（缩放 100%）") || !statusProgressIsAligned("画布尺寸 1200x800") || statusProgressIsAligned("画布尚未对齐") {
		t.Fatal("statusProgressIsAligned string rules mismatch")
	}
	// WM_GETTEXT window text retains raw invite error so native probes/a11y see it.
	inviteSt := computeStatusBar(statusInput{Joined: false, Ready: true})
	if got := statusWindowText(inviteSt, "房间令牌无效"); !strings.Contains(got, "令牌无效") {
		t.Fatalf("status window text must include raw invite error: %q", got)
	}
	if got := statusWindowText(inviteSt, ""); got != inviteSt.Text {
		t.Fatalf("without invite error status window text should be title: %q", got)
	}
}

func TestParityW2StatusProgressETABytesAndIndeterminateCenter(t *testing.T) {
	if got := formatStatusETA(0); got != "估算中" {
		t.Fatalf("eta 0 unknown label: %q", got)
	}
	for sec, want := range map[int]string{5: "约 5 秒", 59: "约 59 秒", 60: "约 1 分", 61: "约 1 分 1 秒", 3599: "约 59 分 59 秒"} {
		if got := formatStatusETA(sec); got != want {
			t.Errorf("formatStatusETA(%d) = %q want %q", sec, got, want)
		}
	}
	if formatTransferBytes(1536) != "1 KB" || formatTransferBytes(1048576) != "1.0 MB" || formatTransferBytes(-10) != "0 B" || formatTransferBytes(512) != "512 B" {
		t.Fatalf("byteLabel integer KB mismatch: %s / %s", formatTransferBytes(1536), formatTransferBytes(1048576))
	}
	done := computeStatusBar(statusInput{Joined: true, StateLoaded: true, Busy: true, Stage: "sharingDocument", TransferLoaded: 100, TransferTotal: 100, TransferETA: 0})
	if done.PercentText != "100%" || done.ETAText != "即将完成" || strings.Contains(done.Detail, "估算中") || done.Progress != 1 || !done.CanCancel {
		t.Fatalf("completion ETA/cancel wrong: %+v", done)
	}
	if f, ok := statusProgressFraction(150, 100); !ok || f != 1 {
		t.Fatalf("fraction clamp >1 failed: %v %v", f, ok)
	}
	if f, ok := statusProgressFraction(0, 0); ok || f != 0 {
		t.Fatalf("zero total must be nil fraction: %v %v", f, ok)
	}
	for _, scaleV := range []int32{1, 2} {
		scale := func(v int32) int32 { return v * scaleV }
		for _, logicalW := range []int32{24, 60, 160, 300} {
			track := scale(logicalW)
			var baseX int32 = -1
			for _, ph := range []float64{0, 0.13, 0.5, 0.87, 1} {
				x, w := statusIndeterminateSegment(track, ph, true, scale)
				if x < 0 || x+w > track || w <= 0 {
					t.Fatalf("reduce-motion segment escaped track=%d x=%d w=%d", track, x, w)
				}
				if baseX == -1 {
					baseX = x
				} else if x != baseX {
					t.Fatalf("reduce-motion segment must stay centered/static: x %d != %d", x, baseX)
				}
			}
			x0, w0 := statusIndeterminateSegment(track, 0, true, scale)
			wantCenter := (track - w0) / 2
			d := x0 - wantCenter
			if d < 0 {
				d = -d
			}
			if d > 1 {
				t.Fatalf("reduce-motion segment not centered: got x=%d want ~%d", x0, wantCenter)
			}
			a, wa := statusIndeterminateSegment(track, 0, false, scale)
			b, _ := statusIndeterminateSegment(track, 1, false, scale)
			if a != 0 || (wa < track && b <= a) || wa <= 0 {
				t.Fatalf("animated segment endpoints wrong: a=%d b=%d wa=%d", a, b, wa)
			}
		}
	}
	if _, segW := statusIndeterminateSegment(300, 0, true, func(v int32) int32 { return v }); segW != 96 {
		t.Fatalf("track 300 segment width want 96 got %d", segW)
	}
	for _, ms := range []int64{0, 550, 1100, 1650, 2200, -1100, 999999} {
		if p := statusIndeterminatePhase(ms); p < 0 || p > 1 {
			t.Fatalf("phase out of [0,1] at %d: %f", ms, p)
		}
	}
	if statusIndeterminatePhase(0) != 0 || statusIndeterminatePhase(1100) != 1 || statusIndeterminatePhase(2200) != 0 {
		t.Fatal("ping-pong phase endpoints wrong")
	}
}

func TestParityW2EmptyStateMacMatrixDisabledAndRowTail(t *testing.T) {
	chat := buildEmptyState("chat", "", false, true)
	if chat.Icon != "message-square" || chat.Title != "还没有发言" || chat.Desc != "在这块画布下边聊边改，先说第一句吧。" || chat.PrimaryAction != "focus-draft" || !chat.PrimaryEnabled {
		t.Fatalf("chat empty mismatch: %+v", chat)
	}
	comment := buildEmptyState("comments", "", false, true)
	if comment.Icon != "pin" || comment.Title != "还没有评论" || comment.Desc != "选一个图层，或点「画布选点」标出位置。" || comment.PrimaryLabel != "画布选点" || comment.SecondaryAction != "switch-chat" || !comment.PrimaryEnabled {
		t.Fatalf("comment empty mismatch: %+v", comment)
	}
	disabled := buildEmptyState("comments", "", false, false)
	if disabled.PrimaryEnabled || disabled.PrimaryLabel != "画布选点" || disabled.SecondaryAction != "switch-chat" {
		t.Fatalf("unavailable canvas must render disabled pick button plus switch action: %+v", disabled)
	}
	for _, scaleV := range []int32{1, 2} {
		scale := func(v int32) int32 { return v * scaleV }
		for _, w := range []int32{200, 240, 310, 360} {
			l := emptyStateRects(scale(w), scale(300), disabled, scale)
			if emptyStateActionAt((l.Primary.L+l.Primary.R)/2, (l.Primary.T+l.Primary.B)/2, l, disabled) != "" {
				t.Fatalf("disabled primary button must not fire at w=%d", w)
			}
			if got := emptyStateActionAt((l.Secondary.L+l.Secondary.R)/2, (l.Secondary.T+l.Secondary.B)/2, l, disabled); got != "switch-chat" {
				t.Fatalf("secondary switch-chat must remain clickable: %q", got)
			}
			if l.Primary.B > l.Secondary.T && l.Primary.R > l.Secondary.L {
				t.Fatalf("primary and secondary overlap at w=%d: %+v", w, l)
			}
		}
	}
	sp := buildEmptyState("comments", "", true, false)
	if sp.Title != "仅聊天 · 未绑定画布" || sp.Icon != "message-circle" || sp.PrimaryAction != "switch-chat" || sp.SecondaryAction != "" {
		t.Fatalf("spectator empty must use Mac primary switch-chat: %+v", sp)
	}
	act := buildEmptyState("activity", "", false, true)
	if act.Desc != "成员的移动、选中和修改会出现在这里" || act.PrimaryLabel != "" || act.SecondaryLabel != "" {
		t.Fatalf("activity empty mismatch: %+v", act)
	}
	tail := threadReplyTailSpec(0)
	if tail.Kind != "row" || tail.Title != "还没有回复，在下方写下第一句" {
		t.Fatalf("thread tail row mismatch: %+v", tail)
	}
	if threadReplyTailSpec(2).Kind == "row" {
		t.Fatal("non-empty replies must not show empty tail")
	}
}

func TestParityW2ComposerGateFallbackAndDraftCarry(t *testing.T) {
	commentGate := composerGateInput{Joined: true, Tab: "comments", CanvasAvailable: true, SelectionCount: 1, HasDraft: true}
	if !canPostMessage(commentGate) || !sendButtonEnabled(commentGate) {
		t.Fatal("valid selection comment with draft must be postable")
	}
	noTarget := commentGate
	noTarget.SelectionCount = 0
	if canPostMessage(noTarget) || sendButtonEnabled(noTarget) {
		t.Fatal("comment without point/selection must not post")
	}
	specGate := noTarget
	specGate.Spectator = true
	specGate.PointSet = true
	if canPostMessage(specGate) {
		t.Fatal("spectator must never post canvas comments")
	}
	replyInSpec := composerGateInput{Joined: true, Thread: 7, Spectator: true, HasDraft: true}
	if !canPostMessage(replyInSpec) {
		t.Fatal("thread reply follows Mac connected canPost rule even for spectator")
	}
	if sendButtonEnabled(composerGateInput{Joined: true, Tab: "chat", Pending: true, HasDraft: true}) {
		t.Fatal("pending send disables send button")
	}
	// Place comment kind resolution never uses stale replyTarget once cleared by point pick.
	if kind, target := postKindAndTarget("comments", 0, 42); kind != "reply" || target != 42 {
		t.Fatalf("inline reply kind/target wrong: %s %d", kind, target)
	}
	if kind, target := postKindAndTarget("comments", 0, 0); kind != "comment" || target != 0 {
		t.Fatalf("top comment kind/target must not reuse old replyTarget: %s %d", kind, target)
	}

	drafts := map[string]string{"comments": "未写完的评论草稿"}
	carried := draftsAfterSwitchToChat(drafts)
	if carried["chat"] != "未写完的评论草稿" || carried["comments"] != "未写完的评论草稿" || drafts["chat"] != "" {
		t.Fatalf("draft carry must copy to chat and keep source + not mutate input: %+v / %+v", carried, drafts)
	}
	if got := switchToChatTitleForDrafts(drafts); got != "切到发言（带走草稿）" {
		t.Fatalf("switch title with empty chat wrong: %q", got)
	}
	both := map[string]string{"comments": "评论稿", "chat": "发言稿"}
	carried2 := draftsAfterSwitchToChat(both)
	if carried2["chat"] != "发言稿" || carried2["comments"] != "评论稿" {
		t.Fatal("existing non-empty chat draft must never be overwritten")
	}
	if got := switchToChatTitleForDrafts(both); got != "切到发言（保留各自草稿）" {
		t.Fatalf("switch title with both drafts wrong: %q", got)
	}
	if got := switchToChatTitleForDrafts(map[string]string{}); got != "切到发言" {
		t.Fatalf("plain switch title wrong: %q", got)
	}

	// Central comment empty card suppresses duplicate composer fallback banner.
	fbHidden := commentFallbackSpecFor(commentGateWithNoPoint(), true, 0, drafts)
	if fbHidden.Visible {
		t.Fatal("fallback banner must be hidden while central comment empty card is shown")
	}
	fbShown := commentFallbackSpecFor(commentGateWithNoPoint(), true, 3, drafts)
	if !fbShown.Visible || !fbShown.CanPick || fbShown.Text != "还没有评论点位：可先画布选点，或切到「发言」。" {
		t.Fatalf("fallback banner must show for non-empty room lacking point: %+v", fbShown)
	}
	fbSpec := commentFallbackSpecFor(composerGateInput{Joined: true, Tab: "comments", Spectator: true}, false, 3, drafts)
	if !fbSpec.Visible || fbSpec.CanPick || fbSpec.Text != "仅聊天模式不带画布点位；可切到「发言」，评论草稿会保留。" {
		t.Fatalf("spectator fallback banner wrong: %+v", fbSpec)
	}
	for _, scaleV := range []int32{1, 2} {
		scale := func(v int32) int32 { return v * scaleV }
		for _, w := range []int32{220, 280, 350, 420} {
			r := fallbackBannerLayout(scale(w), scale(500), fbShown, scale)
			if r.Box.L < 0 || r.Box.R > scale(w) || r.Text.B > r.Pick.T || r.Pick.R > r.Chat.L || r.Chat.R > r.Box.R || r.Chat.B > r.Box.B {
				t.Fatalf("fallback banner overlap/escape w=%d: %+v", w, r)
			}
		}
	}
	if panelComposerPlaceholder("comments", 0, 42) != "写回复…" || panelComposerPlaceholder("comments", 0, 0) != "写评论…" || panelComposerPlaceholder("chat", 0, 0) != "向房间发言…" {
		t.Fatal("Mac composer placeholders mismatch")
	}
	title, snip := replyBannerLine("林青", "第一行\n第二行   补充")
	if title != "回复 林青" || snip != "第一行 第二行 补充" {
		t.Fatalf("reply banner text wrong: %q / %q", title, snip)
	}
	if !sameCanvasPoint(map[string]any{"x": float64(0.5), "y": float64(0.2)}, map[string]any{"x": 0.5, "y": 0.2}) {
		// mixed float64/int representation comparison must still work or return false deterministically
		if !sameCanvasPoint(map[string]any{"x": float64(0.5), "y": float64(0.2)}, map[string]any{"x": float64(0.5), "y": float64(0.2)}) {
			t.Fatal("identical points must compare equal")
		}
	}
	if sameCanvasPoint(map[string]any{"x": 0.5, "y": 0.2}, map[string]any{"x": 0.6, "y": 0.2}) {
		t.Fatal("different points must not compare equal")
	}
}

func commentGateWithNoPoint() composerGateInput {
	return composerGateInput{Joined: true, Tab: "comments", CanvasAvailable: true, SelectionCount: 0, PointSet: false}
}

func TestParityW2ActivityPromptAndRoomExitAndEscPriority(t *testing.T) {
	peers := []map[string]any{
		{"id": "me", "name": "我", "actionActive": true, "action": "正在改稿"},
		{"id": "p1", "name": "甲", "actionActive": true, "action": "   ", "spectator": false},
		{"id": "p2", "name": "乙", "actionActive": true, "action": "移动封面", "spectator": true},
		{"id": "p3", "name": "林青", "actionActive": true, "action": "正在移动标题", "color": "#CDE098"},
		{"id": "p4", "name": "王五", "actionActive": true, "action": "移动色块"},
	}
	if got := panelActivityPromptText(peers, "me"); got != "林青 正在移动标题" {
		t.Fatalf("activity prompt must use first real active peer action starting with 正在: %q", got)
	}
	peers[3]["action"] = "调整字距"
	if got := panelActivityPromptText(peers, "me"); got != "林青 正在操作 · 调整字距" {
		t.Fatalf("non-正在 action prefix rule wrong: %q", got)
	}
	if got := panelActivityPromptText(peers[:2], "me"); got != "" {
		t.Fatalf("no qualifying active peer must be silent: %q", got)
	}

	if otherMembersCount(peers, "me") != 4 {
		t.Fatalf("otherMembersCount must exclude only self: %d", otherMembersCount(peers, "me"))
	}
	if !needsRoomExitConfirm(true, true, false, peers, "me") || needsRoomExitConfirm(true, false, false, peers, "me") || needsRoomExitConfirm(true, true, true, peers, "me") {
		t.Fatal("room exit confirmation ownership/closed rules wrong")
	}
	mt, body, cancel, ok := roomExitPrompt("封面稿", 3, false)
	if mt != "结束这个协作房间？" || body != "还有 3 位成员在线。结束「封面稿」后，他们会断开连接，房间内的评论和发言记录会消失。" || cancel != "继续协作" || ok != "结束房间" {
		t.Fatalf("room exit copy mismatch: %q %q %q %q", mt, body, cancel, ok)
	}
	_, body2, _, okQuit := roomExitPrompt("<未命名>", 1, true)
	if !strings.Contains(body2, "结束这个房间后") || okQuit != "结束房间并退出" {
		t.Fatalf("unnamed quit room exit copy wrong: %q %q", body2, okQuit)
	}

	// Esc priority: IME composition cancels IME first and never touches panel state.
	fullStack := escStackState{IMEComposing: true, PickerOpen: true, FocusedNotice: true, InfoOpen: true, HistoryOpen: true, ReplyTarget: 9, Thread: 3}
	if got := escAction(fullStack); got != "ime-cancel" {
		t.Fatalf("IME composing Esc must return ime-cancel, got %q", got)
	}
	fullStack.IMEComposing = false
	if escAction(fullStack) != "close-picker" {
		t.Fatal("picker Esc should run before panel cards/popovers")
	}
	fullStack.PickerOpen = false
	if escAction(fullStack) != "dismiss-notice" {
		t.Fatal("focused reply notice dismiss should precede popovers")
	}
	fullStack.FocusedNotice = false
	if escAction(fullStack) != "close-history" || (func() string { s := fullStack; s.HistoryOpen = false; return escAction(s) })() != "close-info" {
		t.Fatal("history/info popovers should close before inline reply/thread")
	}
	st2 := escStackState{ReplyTarget: 42, Thread: 7}
	if escAction(st2) != "cancel-inline-reply" {
		t.Fatal("Esc must cancel inline reply before backing out of thread")
	}
	st2.ReplyTarget = 0
	if escAction(st2) != "back-thread" {
		t.Fatal("Esc should go back from thread when nothing else open")
	}
	st2.Thread = 0
	if escAction(st2) != "" {
		t.Fatal("idle Esc must be no-op")
	}
	if noticeSlotForFocus(0, []uintptr{11, 12}, []uintptr{21, 22}) != -1 || noticeSlotForFocus(12, []uintptr{11, 12}, []uintptr{21, 22}) != 1 || noticeSlotForFocus(21, []uintptr{11, 12}, []uintptr{21, 22}) != 0 {
		t.Fatal("noticeSlotForFocus mapping wrong")
	}

	// Source-level IME guard verification in main loop.
	srcBytes, err := os.ReadFile("panel_windows.go")
	if err != nil {
		t.Fatal(err)
	}
	src := string(srcBytes)
	mIdx := strings.Index(src, "func main() {")
	if mIdx < 0 {
		t.Fatal("main not found")
	}
	mainBody := src[mIdx:]
	escIdx := strings.Index(mainBody, "m.W == 27")
	imeEscIdx := strings.Index(mainBody, "imeComposing(f)")
	enterIdx := strings.Index(mainBody, "m.W == 13")
	if escIdx < 0 || imeEscIdx < 0 || enterIdx < 0 || !(escIdx < imeEscIdx && imeEscIdx < enterIdx) {
		t.Fatalf("main loop must guard Esc with imeComposing before Enter handling: esc=%d ime=%d enter=%d", escIdx, imeEscIdx, enterIdx)
	}
	enterBlock := mainBody[enterIdx:]
	if end := strings.Index(enterBlock, "shouldDialogFilterMessage("); end > 0 {
		enterBlock = enterBlock[:end]
	}
	imeEnterRel := strings.Index(enterBlock, "imeComposing(f)")
	sendRel := strings.Index(enterBlock, "ui.action(sendID)")
	if imeEnterRel < 0 || sendRel < 0 || imeEnterRel > sendRel {
		t.Fatal("Enter send must be guarded by !imeComposing before ui.action(sendID)")
	}
}

func TestParityW2DiscussionMergeOrderingBaselineReadAndListActivation(t *testing.T) {
	entries := []map[string]any{parityEntry(1, "a", "comment", 0), parityEntry(2, "b", "reply", 1), parityEntry(5, "c", "chat", 0)}
	feed := []map[string]any{
		parityEntry(10, "b", "event", 0),
		parityEntry(11, "b", "reaction", 0), // room-level reaction (target nil)
		{"id": float64(12), "kind": "reaction", "target": float64(5), "body": "👍"},
	}
	rows := mergeMacRoomRows(entries, true, feed)
	if len(rows) != 5 {
		t.Fatalf("expected 5 merged rows (3 entries + event + room reaction), got %d: %+v", len(rows), rows)
	}
	for i := 1; i < len(rows); i++ {
		if parityNum(rows[i-1], "id") >= parityNum(rows[i], "id") {
			t.Fatal("merged rows must be sorted ascending by id")
		}
	}
	acts := discussionViewFor("activity", 0, rows)
	if len(acts) != 1 || parityNum(acts[0], "id") != 10 {
		t.Fatalf("activity view must show newest events first: %+v", acts)
	}
	chatView := discussionViewFor("chat", 0, rows)
	if len(chatView) != 2 || parityNum(chatView[0], "id") != 5 || parityNum(chatView[1], "id") != 11 {
		t.Fatalf("chat view must include chat + room-level reactions, exclude targeted reactions: %+v", chatView)
	}
	// Thread detail root + replies ascending even when input rows shuffled.
	shuffled := []map[string]any{parityEntry(4, "b", "reply", 1), parityEntry(1, "a", "comment", 0), parityEntry(3, "c", "reply", 1), parityEntry(9, "x", "reply", 99)}
	detail := discussionViewFor("comments", 1, shuffled)
	if len(detail) != 3 || parityNum(detail[0], "id") != 1 || parityNum(detail[1], "id") != 3 || parityNum(detail[2], "id") != 4 {
		t.Fatalf("thread detail order wrong: %+v", detail)
	}
	if discussionViewFor("comments", 404, shuffled) != nil && len(discussionViewFor("comments", 404, shuffled)) != 0 {
		t.Fatal("missing root must not render unrelated replies")
	}
	// Comment root sort by latest reply descending.
	crows := []map[string]any{parityEntry(1, "a", "comment", 0), parityEntry(2, "a", "comment", 0), parityEntry(5, "b", "reply", 1)}
	roots := discussionViewFor("comments", 0, crows)
	if len(roots) != 2 || parityNum(roots[0], "id") != 1 {
		t.Fatalf("comment root with newest reply must sort first: %+v", roots)
	}
	// Legacy fallback when entries missing uses feed.
	legacy := mergeMacRoomRows(nil, false, feed)
	if len(legacy) != 3 {
		t.Fatalf("legacy feed-only merge wrong count: %d", len(legacy))
	}

	seen := map[int]int{}
	seedRows := []map[string]any{parityEntry(3, "other", "chat", 0), parityEntry(4, "other", "reply", 3), parityEntry(8, "other", "comment", 0), parityEntry(9, "me", "reply", 8)}
	seedBaselineSeen(seen, seedRows)
	if seen[3] != 4 {
		t.Fatalf("baseline chat root must seed seen to latest chat/reply id, got %v", seen)
	}
	if _, ok := seen[8]; ok {
		t.Fatalf("Mac baseline only seeds chat roots, comments stay unseeded: %v", seen)
	}
	if listActivateAction("comments", 0) != "open-thread" || listActivateAction("chat", 0) != "mark-read" || listActivateAction("comments", 5) != "none" {
		t.Fatal("list activation model wrong")
	}
	alts := parseAlternatives([]any{map[string]any{"name": "原稿", "token": "TOK1"}, map[string]any{"name": "", "token": "BAD"}})
	if len(alts) != 1 || alts["原稿"] != "TOK1" {
		t.Fatalf("alternatives parse wrong: %+v", alts)
	}
}

func TestParityW2CanvasTokensLayoutMotionAndBudouX(t *testing.T) {
	pf, pb := pinSurfaceTokens(false)
	if pf != cSurface || pb != cHairline {
		t.Fatalf("idle pin tokens wrong: %x %x", pf, pb)
	}
	af, ab := pinSurfaceTokens(true)
	if af != cAccentFill || ab != cHairline {
		t.Fatal("active pin must use accentFill + hairline")
	}
	_, _, _, detailSel := previewSurfaceTokens(true)
	sf, _, _, detailIdle := previewSurfaceTokens(false)
	if detailSel != cInk || detailIdle != cMuted || sf != cSurface {
		t.Fatal("preview detail token rules wrong")
	}
	if contrastRatio(cInk, af) < 4.5 || contrastRatio(detailSel, af) < 4.5 || contrastRatio(detailIdle, sf) < 4.5 || contrastRatio(cCoralInk, cCoralSoft) < 4.5 {
		t.Fatal("pin/preview text contrast below 4.5:1")
	}
	w, h, bh := previewCardSize(200, 0, 300, 500)
	if w != 300 || bh != 60 || h != 144 {
		t.Fatalf("previewCardSize clamp wrong: w=%d h=%d bh=%d", w, h, bh)
	}
	_, h2, _ := previewCardSize(10, 2, 320, 500)
	if h2 != 20+108 {
		t.Fatalf("previewCardSize bodyH min 20 with replies wrong: h=%d", h2)
	}
	for _, width := range []int32{140, 192, 245, 320} {
		for _, bodyH := range []int32{20, 40, 60} {
			s := previewTextSlotsFor(width, bodyH+108, bodyH, true, 76)
			if s.Name.B > s.Body.T || s.Body.B > s.Replies.T || s.Replies.B > bodyH+108 || s.Name.R > width-12 {
				t.Fatalf("preview text slots overlap/escape w=%d bh=%d: %+v", width, bodyH, s)
			}
		}
	}
	if !peerOverlayVisible(map[string]any{"id": "a", "actionActive": true}, "me") || peerOverlayVisible(map[string]any{"id": "b", "spectator": true}, "me") || peerOverlayVisible(map[string]any{"id": "c", "relaxed": true}, "me") || peerOverlayVisible(map[string]any{"id": "me"}, "me") {
		t.Fatal("peerOverlayVisible must exclude self/spectator/relaxed/empty id")
	}
	if editBoxTagLabel("林青", true) != "林青 编辑" || editBoxTagLabel("林青", false) != "林青" {
		t.Fatal("edit box tag label suffix wrong")
	}

	// Motion: delayedFlag now untagged and runs on macOS directly.
	var flag delayedFlag
	t0 := time.Now()
	if flag.update(true, t0) || flag.update(true, t0.Add(299*time.Millisecond)) {
		t.Fatal("delayedFlag must not flash before 300ms")
	}
	if !flag.update(true, t0.Add(300*time.Millisecond)) {
		t.Fatal("delayedFlag must show at 300ms")
	}
	if !flag.update(false, t0.Add(400*time.Millisecond)) {
		t.Fatal("delayedFlag must respect 500ms minimum visibility")
	}
	if flag.update(false, t0.Add(801*time.Millisecond)) {
		t.Fatal("delayedFlag must dismiss once 500ms minimum elapsed")
	}
	// FeedbackLife alpha curves (CanvasFeedback.swift).
	if a := feedbackLifeAlpha(0, 0, 0, false, 1, "activity", false); a != 0 {
		t.Fatalf("feedback initial alpha want 0 got %f", a)
	}
	if mid := feedbackLifeAlpha(0.08, 0, 0, false, 1, "activity", false); mid <= 0.5 {
		t.Fatalf("ease-out cubic midpoint should exceed linear: %f", mid)
	}
	if a := feedbackLifeAlpha(0.16, 0, 0, false, 1, "activity", false); a < 0.999 {
		t.Fatalf("feedback end of entrance should reach 1: %f", a)
	}
	if a := feedbackLifeAlpha(0.085, 0, 0.05, true, 0.8, "activity", false); a < 0.599 || a > 0.601 {
		t.Fatalf("feedback exit linear from exitAlpha wrong: %f", a)
	}
	if a := feedbackLifeAlpha(0.2, 0, 0, false, 1, "activity", true); a != 1 {
		t.Fatalf("reduced motion feedback must finish by 0.15s: %f", a)
	}
	if alpha, dy, sc := previewEntranceSample(0, false); alpha != 0 || dy != 4 || sc < 0.969 || sc > 0.971 {
		t.Fatalf("preview initial frame wrong: %f %f %f", alpha, dy, sc)
	}
	if alpha, dy, sc := previewEntranceSample(0.05, true); dy != 0 || sc != 1 || alpha <= 0 || alpha >= 1 {
		t.Fatalf("reduced preview entrance must have zero offset/scale and partial alpha: %f %f %f", alpha, dy, sc)
	}
	if alpha, dy := emptyEntranceSample(0, false); alpha != 0 || dy != 6 {
		t.Fatalf("empty initial entrance wrong: %f %f", alpha, dy)
	}
	if alpha, dy := emptyEntranceSample(0.15, true); alpha < 0.999 || dy != 0 {
		t.Fatalf("reduced empty entrance should fade over 0.15s without offset: %f %f", alpha, dy)
	}

	// BudouX model parity: exact reference scoring cross-check.
	m := budouxSimplifiedModel()
	mt := budouxTraditionalModel()
	if m == nil || mt == nil {
		t.Fatal("embedded BudouX models failed to load")
	}
	s := "房间协作同步画布评论"
	got := phraseBreakUTF16Offsets(s, false)
	runes := []rune(s)
	want := map[int]bool{}
	for i := 1; i < len(runes); i++ {
		score := m.baseline
		for _, f := range budouxFeatures {
			l := i + f.start
			r := l + f.size
			if l >= 0 && r <= len(runes) {
				score += 2 * m.weights[f.group][string(runes[l:r])]
			}
		}
		if score > 0 {
			want[i] = true
		}
	}
	if len(got) != len(want) {
		t.Fatalf("BudouX offsets count mismatch: got %d want %d (%v vs %v)", len(got), len(want), got, want)
	}
	for off := range want {
		if !got[off] {
			t.Fatalf("BudouX missing expected UTF16 offset %d: got %v want %v", off, got, want)
		}
	}
	// Surrogate pair + ZWJ grapheme cluster never splits mid-cluster; U+200B offset accounting.
	emojiText := "标题👨‍👩‍👧‍👦收尾"
	emojiBreaks := phraseBreakOffsets(emojiText)
	clusters := graphemeClusterStartUTF16(emojiText)
	for off := range emojiBreaks {
		if !clusters[off] {
			t.Fatalf("break offset %d is not a grapheme cluster start", off)
		}
	}
	withZWSP := phraseBreakUTF16Offsets("标题\u200B协作", false)
	// Reference offsets on stripped scalars mapped back to original UTF-16 positions [0,1,3,4].
	srcOffsets := []int{0, 1, 3, 4}
	scalars := []string{"标", "题", "协", "作"}
	wantZWSP := map[int]bool{}
	for i := 1; i < len(scalars); i++ {
		score := m.baseline
		for _, f := range budouxFeatures {
			l := i + f.start
			r := l + f.size
			if l >= 0 && r <= len(scalars) {
				score += 2 * m.weights[f.group][strings.Join(scalars[l:r], "")]
			}
		}
		if score > 0 {
			wantZWSP[srcOffsets[i]] = true
		}
	}
	if len(withZWSP) != len(wantZWSP) {
		t.Fatalf("ZWSP offset mapping count mismatch: got %v want %v", withZWSP, wantZWSP)
	}
	for off := range wantZWSP {
		if !withZWSP[off] {
			t.Fatalf("ZWSP offset mapping missing %d: got %v want %v", off, withZWSP, wantZWSP)
		}
	}

	// Protected groups: "12 px" and "—— 标题" disallow interior breaks.
	protText := "宽度 12 px 与—— 标题"
	prot := protectedConnectedGroupOffsets(protText)
	u16of := func(sub string) int { return byteIndexToUTF16(protText, strings.Index(protText, sub)) }
	beforePX := u16of("px")
	if headingLineBreakAllowed(protText, beforePX, map[int]bool{beforePX: true}, prot) {
		t.Fatal("must not break between number and unit inside connected group '12 px'")
	}
	if !headingLineBreakAllowed("hello world", 5, map[int]bool{}, nil) {
		t.Fatal("non-Han boundary should defer to native break rule (true)")
	}
	if headingLineBreakAllowed("标题中文", 1, map[int]bool{}, nil) {
		t.Fatal("Han boundary without BudouX score must return false")
	}
	tokens := splitPhraseWrapTokens("hello world 房间协作同步")
	joined := strings.Join(tokens, "")
	if joined != "hello world 房间协作同步" {
		t.Fatalf("splitPhraseWrapTokens must preserve exact bytes: %q", joined)
	}
	for _, tok := range tokens {
		if strings.HasPrefix(tok, "h") || strings.HasPrefix(tok, "w") {
			if strings.TrimSpace(tok) != "hello" && strings.TrimSpace(tok) != "world" {
				t.Fatalf("ASCII word must not be split into fragments: %q (tokens=%q)", tok, tokens)
			}
		}
	}
	if !isHanRune('房') || isHanRune('A') || isHanRune('あ') {
		t.Fatal("isHanRune classification wrong")
	}
}

func TestNormalizeDPIBounds(t *testing.T) {
	for _, tc := range []struct{ in, want int32 }{
		{96, 96}, {144, 144}, {192, 192}, {480, 480}, {0, 96}, {-1, 96}, {95, 96}, {481, 96},
	} {
		if got := normalizeDPI(tc.in); got != tc.want {
			t.Fatalf("normalizeDPI(%d)=%d want %d", tc.in, got, tc.want)
		}
	}
}
