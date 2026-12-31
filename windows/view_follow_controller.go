package main

// OS-agnostic view-follow / auto-align controller driven by the panel timer
// (Mac ViewFollow parity, top-left screen coordinates). Unit-tested on every GOOS.

import (
	"fmt"
	"math"
	"strings"
	"time"
)

// Runtime injection so the whole state machine is unit-tested offline (Mac ViewFollowRuntime parity).
type vfFitTrigger int

const (
	vfFitFailed vfFitTrigger = iota
	vfFitMenu
	vfFitShortcut
)

type vfRuntime struct {
	IsTrusted     func() bool
	Available     func() bool // connected/editable document (overlay availability)
	HostPID       func() (uint32, bool)
	FrontmostPID  func() (uint32, bool)
	AllowExplicit func(pid uint32) bool
	ReadContext   func(pid uint32) (vfContext, bool)
	PerformFit    func(ctx vfContext) vfFitTrigger
	// PostZoomNotches returns the number of notches actually submitted (0 on failure).
	PostZoomNotches func(notches int, ctx vfContext) int
	// PostPanPixels returns the pixel pan (logical convention) actually applied per axis (K3.1 P1-2).
	PostPanPixels    func(pan vfPoint, ctx vfContext) (appliedX, appliedY float64)
	UserInteracting  func() bool
	SendLocalView    func(payload map[string]any) // nil retracts
	SetViewReporting func(enabled bool)
	ApplyFitMapping  func(screenRect vfRect, zoom float64) bool
}

type vfPendingFit struct {
	kind     string // align | follow
	due      time.Time
	pid      uint32
	baseline vfContext
	memberID string
	shareOn  bool
	trigger  vfFitTrigger
}

const (
	vfStatusFollowing       = "正在跟随成员视角（位置为选中/跨页中心近似，点退出跟随可停止）"
	vfStatusPausedFront     = "已暂停跟随：Affinity 不在前台"
	vfStatusCrossSpread     = "成员位于另一跨页，暂不自动翻页"
	vfStatusOtherSpreadHold = "成员位于另一跨页"
	vfStatusZoomBlocked     = "滚轮缩放方向不符或误差增大，已停止缩放驱动（继续平移跟随）"
	vfStatusZoomSuspended   = "滚轮缩放未生效，已暂停缩放驱动（继续平移跟随）"
	vfStatusNoZoomTitle     = "窗口标题缺少缩放百分比，请改用两点手动对齐"
)

type vfController struct {
	rt vfRuntime

	me          string
	followingID string
	status      string
	shareActive bool

	spreadIndex  int
	spreadBounds vfRect
	hasBounds    bool

	peers         map[string]vfPeerBrief
	peerKnown     bool
	peerTargets   map[string]vfTarget
	target        *vfTarget
	mapping       *vfMapping
	baseline      vfContext
	hasBaseline   bool
	guard         vfZoomGuard
	commandedZoom bool

	pending     *vfPendingFit
	pendingGen  uint64
	nextFollow  time.Time
	nextShare   time.Time
	reporting   bool
	lastSentKey string
	shareSel    *vfPoint
	generation  uint64
}

func newVFController(rt vfRuntime) *vfController {
	return &vfController{rt: rt, peers: map[string]vfPeerBrief{}, peerTargets: map[string]vfTarget{}}
}

func (c *vfController) following() (string, bool) { return c.followingID, c.followingID != "" }
func (c *vfController) followingName() string {
	if p, ok := c.peers[c.followingID]; ok {
		return p.Name
	}
	return ""
}
func (c *vfController) Status() string    { return c.status }
func (c *vfController) ShareActive() bool { return c.shareActive }

func (c *vfController) setSession(spread int, bounds vfRect, hasBounds bool) {
	c.spreadIndex, c.spreadBounds, c.hasBounds = spread, bounds, hasBounds
}

func (c *vfController) setReporting(on bool) {
	if c.reporting == on {
		return
	}
	c.reporting = on
	if c.rt.SetViewReporting != nil {
		c.rt.SetViewReporting(on)
	}
}

func (c *vfController) halt(status string) {
	c.generation++
	c.pending = nil
	c.followingID = ""
	c.target = nil
	c.mapping = nil
	c.hasBaseline = false
	c.guard.resetSession()
	c.setReporting(false)
	c.stopSharing(true, "")
	c.status = status
}

// haltSilent halts follow & share without emitting any network/pipe callbacks (shutdown path, K3.1 P1-6).
func (c *vfController) haltSilent(status string) {
	saved := c.rt
	c.rt.SetViewReporting, c.rt.SendLocalView = nil, nil
	c.halt(status)
	c.rt = saved
}

func (c *vfController) setMe(me string) {
	if me != "" {
		c.me = me
	}
}

func (c *vfController) reset() {
	c.halt("")
	c.peers = map[string]vfPeerBrief{}
	c.peerTargets = map[string]vfTarget{}
	c.peerKnown = false
}

func (c *vfController) stopFollowing(status string) {
	was := c.followingID != ""
	c.generation++
	c.pending = nil
	c.followingID = ""
	c.target = nil
	c.mapping = nil
	c.hasBaseline = false
	c.guard.resetSession()
	c.setReporting(false)
	if status != "" {
		c.status = status
	} else if was {
		c.status = "已退出跟随"
	}
}

func (c *vfController) startSharing() {
	c.shareActive = true
	c.lastSentKey = ""
	c.shareSel = nil
	c.hasBaseline = false
	if pid, ok := c.rt.HostPID(); ok {
		if ctx, ok2 := c.rt.ReadContext(pid); ok2 {
			c.baseline, c.hasBaseline = ctx, true
		}
	}
	c.status = "本端视角分享中（焦点为选中/跨页中心近似，非精确像素视口，停用即撤销）"
	c.emitLocalView(time.Now())
	c.nextShare = time.Now().Add(vfLocalShareInterval)
}

func (c *vfController) stopSharing(retract bool, reason string) {
	should := c.shareActive || c.lastSentKey != ""
	c.shareActive = false
	c.lastSentKey = ""
	c.shareSel = nil
	c.hasBaseline = false
	if retract && should && c.rt.SendLocalView != nil {
		c.rt.SendLocalView(nil)
	}
	if reason != "" {
		c.status = reason
	}
}

// StopAll is the explicit user "stop share / stop follow" entry.
func (c *vfController) StopFollowing() { c.stopFollowing("") }

func (c *vfController) StopSharing() {
	c.stopSharing(true, "已停止分享视角")
}

// AutoAlign runs explicit fit → (350ms) → attach mapping; optionally starts view sharing.
func (c *vfController) AutoAlign(bounds vfRect, hasBounds bool, shareOn bool, now time.Time) bool {
	c.halt("正在自动识别对齐…")
	if hasBounds {
		c.spreadBounds, c.hasBounds = bounds, true
	}
	if !hasBounds || !(bounds.W > 1 && bounds.H > 1) {
		c.status = "跨页尺寸无效，无法自动对齐"
		return false
	}
	if c.rt.Available != nil && !c.rt.Available() {
		c.status = "请先连接 Affinity 文档"
		return false
	}
	if c.rt.IsTrusted != nil && !c.rt.IsTrusted() {
		c.status = "系统权限不可用，无法自动识别对齐"
		return false
	}
	pid, ok := c.hostPID()
	if !ok {
		c.status = "未找到运行中的 Affinity"
		return false
	}
	if c.rt.AllowExplicit != nil && !c.rt.AllowExplicit(pid) {
		c.status = "请先切到 Affinity 窗口再点自动识别对齐"
		return false
	}
	ctx, ok := c.rt.ReadContext(pid)
	if !ok || ctx.PID != pid || !(ctx.Canvas.W > 20 && ctx.Canvas.H > 20) {
		c.status = "读不到 Affinity 窗口或中央画布，请确认窗口未被最小化"
		return false
	}
	if c.rt.PerformFit == nil {
		c.status = "无法触发适应画布"
		return false
	}
	trigger := c.rt.PerformFit(ctx)
	if trigger == vfFitFailed {
		c.status = "无法触发适应画布快捷键（Ctrl+0）"
		return false
	}
	if trigger == vfFitMenu {
		c.status = "已触发「适应」，正在读取画布映射…"
	} else {
		c.status = "已用 Ctrl+0 执行适应画布，正在计算映射…"
	}
	gen := c.generation
	c.pending = &vfPendingFit{
		kind: "align", due: now.Add(350 * time.Millisecond), pid: pid,
		baseline: ctx, shareOn: shareOn, trigger: trigger,
	}
	c.pendingGen = gen
	return true
}

func (c *vfController) hostPID() (uint32, bool) {
	if c.rt.HostPID == nil {
		return 0, false
	}
	return c.rt.HostPID()
}

func (c *vfController) frontmostIs(pid uint32) bool {
	if c.rt.FrontmostPID == nil {
		return false
	}
	p, ok := c.rt.FrontmostPID()
	return ok && p == pid
}

func (c *vfController) finishAutoAlign(pf *vfPendingFit) {
	if (c.rt.IsTrusted != nil && !c.rt.IsTrusted()) || !c.frontmostIs(pf.pid) {
		c.status = "Affinity 窗口或前台状态已变化，已取消自动对齐"
		return
	}
	if pid, ok := c.hostPID(); !ok || pid != pf.pid {
		c.status = "Affinity 窗口或前台状态已变化，已取消自动对齐"
		return
	}
	cur, ok := c.rt.ReadContext(pf.pid)
	if !ok || !vfSameWindow(pf.baseline, cur) {
		c.status = "Affinity 窗口或前台状态已变化，已取消自动对齐"
		return
	}
	if !cur.HasZoom {
		c.status = vfStatusNoZoomTitle
		return
	}
	rect, effZoom, ok := vfFitMapping(cur.Canvas, c.spreadBounds, cur.Zoom)
	if !ok {
		c.status = "画布映射参数异常，请改用两点手动对齐"
		return
	}
	if c.rt.ApplyFitMapping != nil && !c.rt.ApplyFitMapping(rect, effZoom) {
		c.status = "无法创建画布覆层，自动对齐未完成"
		return
	}
	c.mapping = &vfMapping{
		Spread: c.spreadIndex, Zoom: effZoom,
		Center: vfPoint{c.spreadBounds.midX(), c.spreadBounds.midY()}, Canvas: cur.Canvas,
	}
	c.baseline, c.hasBaseline = cur, true
	if cur.CanvasIsEstimate {
		c.status = fmt.Sprintf("已自动识别对齐（缩放 %.0f%%，画布区域按窗口客户区估算）", math.Round(effZoom))
	} else {
		c.status = fmt.Sprintf("已自动识别对齐（缩放 %.0f%%）", math.Round(effZoom))
	}
	if pf.shareOn && c.followingID == "" {
		c.startSharing()
	}
}

// StartFollowing begins following memberID after an explicit reference fit.
func (c *vfController) StartFollowing(memberID string, now time.Time) {
	c.halt("")
	if memberID == "" {
		c.status = "成员 ID 无效，未开始跟随"
		return
	}
	if c.rt.IsTrusted != nil && !c.rt.IsTrusted() {
		c.status = "系统权限不可用，无法跟随成员"
		return
	}
	if c.rt.Available != nil && !c.rt.Available() {
		c.status = "请先连接 Affinity 文档"
		return
	}
	if !c.hasBounds || !(c.spreadBounds.W > 1 && c.spreadBounds.H > 1) {
		c.status = "缺少跨页尺寸，无法跟随成员"
		return
	}
	pid, ok := c.hostPID()
	if !ok || !c.frontmostIs(pid) {
		c.status = "请让 Affinity 保持前台可见后再开始跟随"
		return
	}
	ctx, ok := c.rt.ReadContext(pid)
	if !ok || ctx.PID != pid {
		c.status = "请让 Affinity 保持前台可见后再开始跟随"
		return
	}
	if c.peerKnown {
		brief, exists := c.peers[memberID]
		if !exists {
			c.status = "该成员已离线，未开始跟随"
			return
		}
		if brief.Spectator {
			c.status = "仅聊天成员没有画布视角，无法跟随"
			return
		}
	}
	if c.rt.PerformFit == nil || c.rt.PerformFit(ctx) == vfFitFailed {
		c.status = "无法执行参考适应，未开始跟随（请先手动对齐或切到 Affinity 前台）"
		return
	}
	c.followingID = memberID
	if t, ok := c.peerTargets[memberID]; ok {
		tt := t
		c.target = &tt
	}
	c.baseline, c.hasBaseline = ctx, true
	c.mapping = nil
	c.setReporting(true)
	c.status = "正在执行参考适应，建立跟随基准…"
	gen := c.generation
	c.pending = &vfPendingFit{
		kind: "follow", due: now.Add(350 * time.Millisecond), pid: pid,
		baseline: ctx, memberID: memberID, trigger: vfFitShortcut,
	}
	c.pendingGen = gen
}

func (c *vfController) userInteracting() bool {
	return c.rt.UserInteracting != nil && c.rt.UserInteracting()
}

func (c *vfController) finishFollowReference(pf *vfPendingFit, now time.Time) {
	manual := c.userInteracting()
	pid, ok := c.hostPID()
	if (c.rt.IsTrusted != nil && !c.rt.IsTrusted()) || !ok || pid != pf.pid || !c.frontmostIs(pf.pid) || manual {
		c.stopFollowing("")
		if manual {
			c.status = "参考适应期间有手动操作，已取消跟随"
		} else {
			c.status = "参考适应后窗口/前台状态不满足，已取消跟随"
		}
		return
	}
	ctx, ok := c.rt.ReadContext(pf.pid)
	if !ok || !vfSameWindow(pf.baseline, ctx) || !ctx.HasZoom {
		c.stopFollowing("")
		if ok && vfSameWindow(pf.baseline, ctx) && !ctx.HasZoom {
			c.status = "读不到窗口缩放百分比，无法建立跟随基准，已取消跟随"
		} else {
			c.status = "参考适应后窗口/前台/缩放状态不满足，已取消跟随"
		}
		return
	}
	if c.peerKnown {
		if _, exists := c.peers[pf.memberID]; !exists {
			c.stopFollowing("成员已离线，未开始跟随")
			return
		}
	}
	c.baseline, c.hasBaseline = ctx, true
	c.mapping = &vfMapping{
		Spread: c.spreadIndex, Zoom: ctx.Zoom,
		Center: vfPoint{c.spreadBounds.midX(), c.spreadBounds.midY()}, Canvas: ctx.Canvas,
	}
	if t, ok := c.peerTargets[pf.memberID]; ok {
		if t.FromSelect {
			t.Zoom = ctx.Zoom
		}
		if c.target == nil || c.target.key() != t.key() {
			tt := t
			c.target = &tt
		}
	}
	c.status = vfStatusFollowing
	c.nextFollow = now
}

// ReceiveRemoteView accepts an explicit view event from the followed peer.
func (c *vfController) ReceiveRemoteView(from string, view map[string]any) {
	if c.followingID == "" || c.followingID != from {
		return
	}
	if c.peerKnown {
		if _, exists := c.peers[from]; !exists {
			return
		}
	}
	t, ok := vfParseTarget(view)
	if !ok {
		return
	}
	c.peerTargets[from] = t
	if c.target != nil && c.target.key() == t.key() {
		return
	}
	tt := t
	c.target = &tt
	c.guard.resetTarget()
}

// HandleState updates peer membership, share selection focus and fallback targets.
func (c *vfController) HandleState(dict map[string]any) {
	if dict == nil {
		return
	}
	if rawBool(dict["roomClosed"]) || vfString(dict["type"]) == "left" {
		c.reset()
		return
	}
	if me := vfString(dict["me"]); me != "" {
		c.me = me
	}
	peers := vfDicts(dict["peers"])
	if peers == nil {
		return
	}
	// Mac Bridge.followState parity: our own boxes arrive inside our own peer row (K3.1 P2-1).
	if c.shareActive {
		c.shareSel = nil
		boxes := vfDicts(dict["selectionBoxes"])
		if own := vfOwnSelectionBoxes(peers, c.me); own != nil {
			boxes = own
		}
		if len(boxes) > 0 {
			if pt, ok := vfSelectionCenter(boxes[0], c.spreadBounds); ok {
				c.shareSel = &pt
			}
		}
	}
	next := map[string]vfPeerBrief{}
	var followed map[string]any
	for _, p := range peers {
		id := vfString(p["id"])
		if id == "" {
			continue
		}
		hasView := false
		if v, ok := p["view"].(map[string]any); ok {
			if _, ok2 := vfParseTarget(v); ok2 {
				hasView = true
			}
		}
		next[id] = vfPeerBrief{ID: id, Name: vfString(p["name"]), Spectator: rawBool(p["spectator"]), HasView: hasView}
		if id == c.followingID {
			followed = p
		}
	}
	c.peers, c.peerKnown = next, true
	for id := range c.peerTargets {
		if _, ok := next[id]; !ok {
			delete(c.peerTargets, id)
		}
	}
	// Refresh cached per-peer targets (explicit view wins; else selection fallback).
	for _, p := range peers {
		id := vfString(p["id"])
		if id == "" {
			continue
		}
		localZoom := 100.0
		if id == c.followingID && c.mapping != nil {
			localZoom = c.mapping.Zoom
		}
		if t, has, retracted := vfPeerTargetFromState(p, c.spreadBounds, c.spreadIndex, localZoom); has {
			c.peerTargets[id] = t
		} else if retracted {
			delete(c.peerTargets, id)
		}
	}
	if c.followingID == "" {
		return
	}
	if followed == nil {
		c.stopFollowing("成员已离线，已退出跟随")
		return
	}
	localZoom := 100.0
	if c.mapping != nil {
		localZoom = c.mapping.Zoom
	}
	t, has, retracted := vfPeerTargetFromState(followed, c.spreadBounds, c.spreadIndex, localZoom)
	switch {
	case has:
		if c.target == nil || c.target.key() != t.key() {
			tt := t
			c.target = &tt
			c.guard.resetTarget()
		}
	case retracted:
		c.target = nil
		c.guard.resetTarget()
	}
}

func (c *vfController) emitLocalView(now time.Time) {
	if !c.shareActive || c.followingID != "" || !c.hasBounds || c.rt.SendLocalView == nil {
		return
	}
	pid, ok := c.hostPID()
	if !ok {
		return
	}
	ctx, ok := c.rt.ReadContext(pid)
	if !ok {
		return
	}
	payload, ok := vfLocalViewPayload(ctx, c.spreadIndex, c.spreadBounds, c.shareSel)
	if !ok {
		return
	}
	key := vfPayloadKey(payload)
	if key == c.lastSentKey {
		return
	}
	c.lastSentKey = key
	c.rt.SendLocalView(payload)
}

func (c *vfController) shareTick(now time.Time) {
	if !c.shareActive || c.followingID != "" {
		return
	}
	if now.Before(c.nextShare) {
		return
	}
	c.nextShare = now.Add(vfLocalShareInterval)
	pid, ok := c.hostPID()
	if (c.rt.IsTrusted != nil && !c.rt.IsTrusted()) || !ok || !c.frontmostIs(pid) ||
		(c.rt.Available != nil && !c.rt.Available()) {
		c.stopSharing(true, "已撤销本端视角分享（失焦或状态失效）")
		return
	}
	ctx, ok := c.rt.ReadContext(pid)
	if !ok || !c.hasBaseline || !vfSameWindow(c.baseline, ctx) || !ctx.HasZoom {
		c.stopSharing(true, "已撤销本端视角分享（失焦或状态失效）")
		return
	}
	c.emitLocalView(now)
}

// Tick drives delayed fit completion, local sharing and follow stepping.
func (c *vfController) Tick(now time.Time) {
	if c.pending != nil && now.Sub(c.pending.due) >= 0 {
		pf := c.pending
		if c.pendingGen == c.generation {
			c.pending = nil
			if pf.kind == "align" {
				c.finishAutoAlign(pf)
			} else if pf.kind == "follow" && c.followingID == pf.memberID {
				c.finishFollowReference(pf, now)
			}
		} else {
			c.pending = nil
		}
	}
	c.shareTick(now)
	if c.followingID != "" && c.mapping != nil && !now.Before(c.nextFollow) {
		c.nextFollow = now.Add(vfFollowTickInterval)
		c.followTick(now)
	}
}

func (c *vfController) followTick(now time.Time) {
	member := c.followingID
	if member == "" || c.mapping == nil {
		return
	}
	if c.rt.IsTrusted != nil && !c.rt.IsTrusted() {
		c.stopFollowing("系统权限不可用，已退出跟随")
		return
	}
	pid, ok := c.hostPID()
	if !ok || (c.rt.Available != nil && !c.rt.Available()) {
		c.stopFollowing("Affinity 或文档连接已失效，已退出跟随")
		return
	}
	if !c.frontmostIs(pid) {
		c.status = vfStatusPausedFront
		return
	}
	if c.userInteracting() {
		c.stopFollowing("检测到画布手动操作，已退出跟随")
		return
	}
	ctx, ok := c.rt.ReadContext(pid)
	if !ok || !c.hasBaseline || !vfSameWindow(c.baseline, ctx) {
		c.stopFollowing("Affinity 窗口或文档身份变化，已退出跟随")
		return
	}
	if !ctx.HasZoom {
		c.commandedZoom = false
		c.status = "读不到窗口缩放百分比，仅按最近映射近似跟随（缩放驱动暂停）"
	} else {
		c.guard.evaluate(ctx.Zoom, targetZoomOrZero(c.target))
		// This tick's title reading reflects the command issued on an earlier tick.
		c.guard.observeStall(ctx.Zoom, c.commandedZoom)
		c.commandedZoom = false
	}
	if c.target == nil {
		return
	}
	target := *c.target
	if target.Spread != c.mapping.Spread {
		c.status = vfStatusCrossSpread
		return
	}
	if ctx.HasZoom {
		// Keep the local zoom estimate honest: internal mapping tracks commanded steps,
		// but a live title reading corrects drift before issuing the next step.
		if !c.guard.canDriveZoom(c.mapping.Zoom, target.Zoom) && (c.guard.Suspended || c.guard.Blocked) {
			if c.guard.Blocked {
				c.status = vfStatusZoomBlocked
			} else {
				c.status = vfStatusZoomSuspended
			}
		} else if strings.HasPrefix(c.status, "成员位于另一跨页") || strings.HasPrefix(c.status, "已暂停跟随") ||
			strings.HasPrefix(c.status, "读不到窗口缩放百分比") {
			c.status = vfStatusFollowing
		}
	}
	allowZoom := ctx.HasZoom && c.guard.canDriveZoom(ctx.Zoom, target.Zoom)
	tgt := target
	if !allowZoom {
		tgt.FromSelect = true // pan only
	}
	// Live title zoom (when readable) is authoritative: align before stepping so an
	// ineffective SendInput can never compound the internal zoom (K3.1 P1-2).
	base := vfAlignMappingToLiveZoom(*c.mapping, ctx.Zoom, ctx.HasZoom)
	step := vfMatrixStep(base, tgt, ctx.Canvas)
	next := vfMapping{Spread: step.Next.Spread, Zoom: base.Zoom, Center: base.Center, Canvas: step.Next.Canvas}
	if step.ZoomNotches != 0 && c.rt.PostZoomNotches != nil {
		applied := c.rt.PostZoomNotches(step.ZoomNotches, ctx)
		if applied != 0 {
			c.guard.recordCommand(applied, ctx.Zoom, target.Zoom)
			c.commandedZoom = true
			next.Zoom = vfAppliedZoom(base.Zoom, applied)
		}
	}
	if step.PanPixels != (vfPoint{}) && c.rt.PostPanPixels != nil {
		ax, ay := c.rt.PostPanPixels(step.PanPixels, ctx)
		if ax != 0 || ay != 0 {
			next.Center = vfCenterForAppliedPan(base.Center, ax, ay, base.Zoom)
		}
	}
	c.mapping = &next
	_ = vfStatusOtherSpreadHold
	_ = now
}

func targetZoomOrZero(t *vfTarget) float64 {
	if t == nil {
		return 0
	}
	return t.Zoom
}

func (c *vfController) PeerBriefs() []vfPeerBrief {
	out := make([]vfPeerBrief, 0, len(c.peers))
	for _, p := range c.peers {
		out = append(out, p)
	}
	return out
}
