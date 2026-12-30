# Affinity Together 热盒 v6 接口冻结

基于 aaea661，分支 feat/hotbox-iteration。五席各自遵守上级 SWARM-START.md §3 文件清单，本文件由主控维护。仅离线模拟测试、编译，不接触真实宿主、正式版或公网服务。禁止子席提交、安装、打包或切分支。

## S1 ↔ S2 资源传输

- 路径为现有 relay 前缀下 `/rooms/<24 位房间 ID>/assets/<64 位小写十六进制 sha256>`，PUT/GET，原始字节，Content-Type 为 application/octet-stream。文件名不进入路径。以房间为隔离域，与文档路由相同的 Bearer 鉴权，PUT 限房主 ownerKey，GET 限有效 roomKey。拒绝浏览器 Origin。仅开放有效房间，过期或关闭时回收。旧路由兼容。
- S2 的 `core/assets.mjs` 导出 `maxAssetBytes = 8 * 1024 * 1024`、`assetRoute`（正则，捕获 1 为房间 ID，2 为摘要）及 `async handleAssetRequest({request, hash, authorized, read, write})`。仅使用 Web 标准，兼容 Worker 和 Node 24。`request: Request`，`authorized` 必须严格为 true 才允许访问。`read(hash)` 异步返回 Uint8Array 或 null，`write(hash, bytes)` 异步成功或抛错，配额错误带 `status: 413`。返回 Response，成功 200 或 201，鉴权失败 403，资源不存在 404，过大 413，格式或摘要错误 400，方法不符 405。PUT 要求有效 Content-Length，拒绝空数据，实际流也有上限；PUT/GET 双向核验摘要。S2 另提供匹配的客户端上传下载函数、节流进度及 mock 测试，禁止重定向泄露鉴权。
- S1 负责两种 relay 路由、鉴权、房间级存储回调与清理。Node 请求转标准 Request 时保留流并使用 duplex half。重复摘要幂等，文档与资源累计不超过 maxDocumentBytes，处理并发占额、失败释放及过期清理。Worker 的存储清单与配额应经版本校验持久化，不依赖全局内存。两席间只以本节为准。
- S2 宿主 `documentFonts()` 返回去重的字符串数组，安全回退 []。`captureAssetLayer(layerId)` 只读且核对身份，成功返回 `{bytes:Uint8Array,mime:string,scope:'layer'|'spread'}`，必要时明确标注整跨页预览，禁止冒充单图层或自动发送整页。能力不足时明确报错。保持脚本纯 ASCII，无真实工程写入、无字体文件分发。

## S1 ↔ 原生端

- 沿用 v5 严格默认值。仅允许显式开启 allowAnyBaseline 的房间接受 relaxed，返回 spectator=true，成员可读 relaxed 布尔值。仅聊天禁止所有图层写、恢复同步、光标选区与视口播报，允许聊天、合法评论、回复和回应。state 内 spectator=true 时 paused 为空、calibratable=false。主路径和 hosted 心跳快路径均须验证。
- `joined` 沿用 id、bounds，并补 `spread`（0 起始跨页号）。`state.peers[]` 含 id/name、可选 affinityVersion（沿用 v5 清洗）、fonts（最多 200 个族名，每项最多 80 字符）、view、已有归一化 boxes。view 为 `{spread,zoom,cx,cy,ts?}`，spread 整数 0…100000，zoom 百分数 10…2000，cx/cy 是跨页点坐标，绝对值 ≤1e7，ts 为可选非负安全整数毫秒。保留 v5 无 ts 时的原结构与舍入，拒绝无效值，允许显式清空。仅传族名，不自动上报全机字体库。
- S1 实现 `Session.setViewReporting(enabled)` 控制收到的远端视口事件，Node 输入 `{op:'viewReporting',enabled:Bool}`。启用时对有变化的他人视口发 `{type:'view',from:memberID,view}`。另以 `{op:'view',view:object|null}` 调用 `Session.setLocalView` 独立发布或撤销本端视口。不跟随的发送者也能主动分享。不要用每次心跳刷新 ts 引发回环。S4/S5 按现有 peers、spectator 与 version 消费，忽略未知字段。

## S3 ↔ S5 macOS 主线程

S5 在 Bridge 持有唯一 `let viewFollow = ViewFollow()`（按 Swift 5 主线程隔离要求可用 @MainActor lazy），保留 `let overlay`。S5 提供以下主线程接口供 S3 菜单和 S5 面板共用。

```swift
var followCandidates: [Person] { get } // 排除本人和仅聊天成员
func autoAlignCanvas()
func followMember(_ id: String)
func stopFollowing()
```

S3 在 ViewFollow.swift 实现下列入口，main.swift 仅消费上述 Bridge 接口、bridge.viewFollow.followingMemberID 和现有公开字段。S3 不改 Bridge 或 Overlay。

```swift
@MainActor final class ViewFollow: ObservableObject {
  @Published var followingMemberID: String?
  @Published var lastStatus: String
  @Published private(set) var localShareActive = false
  var shareOnAlign = false // 仅「对齐并分享视角」设置单次授权。普通对齐不分享，停止时撤回。
  // Bridge 从当前成员的 boxes 提取 selectionBoxes，传给 handleStateMessage。
  var applyFitMapping: ((CGRect, CGFloat) -> Void)? // AppKit 全局屏幕坐标的完整跨页矩形，缩放百分数
  var sendLocalView: (([String: Any]?) -> Void)?
  var spreadIndex: Int
  var spreadBounds: CGRect
  init()
  func autoAlign(spreadBounds: CGRect, overlay: Overlay) -> Bool
  func startFollowing(memberID: String, overlay: Overlay, onSendView: @escaping ([String: Any]) -> Void)
  func stopFollowing()
  func receiveRemoteView(_ view: [String: Any], from memberID: String, overlay: Overlay)
  func handleStateMessage(_ dict: [String: Any])
  func reset()
}
```

- S5 在 joined 设置 spreadIndex、spreadBounds，接好弱引用闭包。applyFitMapping 调用 S5 新增 `Overlay.applyFitMapping(_ rect: CGRect, zoom: CGFloat)`，记录当前窗口身份并复用手动校准后的显示逻辑。保留 calibrate()。sendLocalView 与 onSendView 都向 Node 发 op=view，nil 转 NSNull。S5 在开始/停止跟随时切换 viewReporting，转发 state 与 view，离房、切换或失效时调用 reset() 并停止事件，手动对齐前停止跟随。候选离线时退出，界面可见 lastStatus 与退出入口。避免对同一条视口重复执行。
- S3 只在显式操作后启动 AX 或事件。自动对齐成功后可通过 sendLocalView 报告本地视角，跟随时不回传被跟随者的视角。handleStateMessage 用于成员离线、选区中心降级及更新。每次事件前校验目标 Affinity 进程、前台窗口和画布、成员及跨页，失焦、无权限、身份变化或停止后取消延迟任务，不向其他应用发操作，不做可能移动图层的普通拖拽。重置清理定时器和映射。测试只跑纯函数，绝不调用系统操作。
- S4 新增 windows/emoji_picker_model.go 及本席 Go 测试。S5 读取设计技能原文，保留中文断行、减少动效、手动校准、已读、草稿、回应和回复。各席反馈实际验证、未验证项和失败，不回退他席更改。

## 双端聊天验收补充（2026-12-31，BRIEF §4）

依据用户提供的六张聊天参考图，保留深色石墨界面与原生操作。S4、S5 各自负责本平台。原图保留在本地 refs-chat，不进入发行包。

1. ref-1 的连续气泡按作者分组。主圆角 18–20 pt，同一作者间距 2–4 pt，跨作者 10–14 pt。成员色只做低比例柔染，避免艳色铺满消息区。
2. ref-2 的鼠尾草色用于自己的气泡，正文对比度至少 4.5∶1。输入条由左侧表情方键、中间胶囊输入框和右侧发送键组成。禁用仍看得清轮廓，窄窗不重叠。
3. ref-3 的回应角标挂在右下，给它留出高度，不覆盖正文。用真实 actionActive/action 显示成员动态，禁止把操作猜成正在打字。
4. ref-4 的回应胶囊显示计数，mine 有细描边，仍用五种允许的回应。头像在线标志与消息未读标志分开，读过的消息清除绿点。
5. ref-5 的 @成员 使用强调色，保留发送原文、中文断行和可读对比度。详情浮层使用 16 pt 圆角、细边与柔阴影，检查原有几何安全区。
6. ref-6 的评论下方保留内联回复。点回复只选择目标并聚焦底部输入框，支持取消、独立草稿与失败恢复。点发言只标已读，保持根列表。减少动效时保持稳定。

Windows 便携包在 resources 下放置 hotbox-v6 标记，只有标记存在时才启用独立副本目录。离线编译和纯逻辑测试之外，双端实际显示、点击和输入法效果单独说明验证范围。


## 全插件色板与风格重设计（2026-12-31 01:48 用户最新指令，覆盖此前「必须深色石墨底」）

用户原话：「颜色和style，聊天界面，整个插件界面，可以趋向这样，可以再设计。」附 ref-4（回应 chip + 彩色柔环头像卡）与 ref-2（暖奶油 + 鼠尾草 + 珊瑚方钮 + 胶囊输入条）。双端 S4（Windows）、S5（Mac 含面板/评论详情/浮层容器）将整个面板（顶栏、在线区、页签、列表/卡片、输入条、菜单提示、状态色）重设计为暖奶油 + 鼠尾草风格，不只改聊天气泡。要求简洁、柔和、克制，不堆渐变/发光/重阴影，整体接近参考图的呼吸感与圆角秩序。既有 F15 未读消失、F16 点发言不跳转、中文断行、减少动效、5 回应白名单、手动对齐和画布选点保留。

统一设计令牌（Mac/Windows 同名色值一致）：
- 窗口/列表底色 canvas：`#F5F2E9`；卡片与气泡/输入框面 surface：`#FCFBF7`；次级填充/未激活 chip raised：`#ECE9DF`；悬停 tint：`#E4E1D5`；细描边 hairline：`#D8D6CA`。
- 主文字 ink：`#1D332A`；次文字 secondary：`#4B5C53`（6.35:1）；弱化文字/时间 muted：`#5C6C63`（canvas 上 4.96:1，不低于 4.5:1）。禁止沿用深色主题下的浅灰/白字在新浅底上出现。
- 鼠尾草填充（自己气泡、主按钮、选中胶囊）accentFill：`#CDE098`；其上的文字统一 ink `#1D332A`（9.44:1）。文字态强调/链接/`@成员` 高亮/focus 描边/mine chip 描边 accentText：`#3B5A24`（canvas 上 7.02:1，在 `#CDE098` 气泡上 5.50:1）。
- mine 回应 chip：底 `#F1F5EA`、1px 描边 accentText `#3B5A24`、字色 ink；普通 chip 底 `#FCFBF7` 或 `#ECE9DF`、描边 hairline。回应添加幽灵钮用细线圆或 `+☺`，不抢视觉。
- 珊瑚点缀 coralFill：`#E8855A`（其上图标/字用 ink `#1D332A`，对比度 5.09:1；禁止白字直接压珊瑚，白字只有 2.65:1）；浅珊瑚暖底 coralSoft：`#F7E2D6`，其上字色用 `#A63A15` 或 ink。左下角表情方键可用 coralSoft 底 + coral 系图标，主发送键可用 accentFill `#CDE098` 底 + ink 向上箭头（或圆角方键，呼应 ref-2 圆角方发送键）。
- 头像与在线点：头像柔彩光环（4–6px 低饱和 pastel 环，如薄荷 `#DDF2E1`、奶油黄 `#F4ECC8`、淡紫 `#E9E1F8`、蜜桃 `#F6E0D4`），右下角小在线圆点 `#3E8E62` 配 surface 色外圈（仅在线成员显示）。消息未读点继续用 accentText/琥珀独立小圆点（与在线圆点位置分离），消息已读即消失。
- 气泡与排版：连续同作者消息**不重复**头像与姓名/时间 metadata（只在同作者第一组消息或组首显示头像与名字，连续气泡紧贴 3–4pt，跨作者 12pt；若头像显示在组内则对齐组底部）。主气泡圆角 18–20pt 连续圆角，对方气泡 surface `#FCFBF7`（可带 1px hairline 或极轻暖影）或成员色 8–10% 暖混，自己气泡 `#CDE098`。右下外沿回应角标可贴在气泡下缘留 18–20pt 专属槽位，绝不遮字。
- 卡片与浮层：评论/提示/详情卡片统一 14–16pt 连续圆角、surface 底、1px hairline、极柔和暖影；16pt 浮层容器；输入条左 coralSoft 表情方键（圆角 10–12pt）+ 中间 surface 胶囊（focus 时 accentText 细描边）+ 右 accentFill 圆角方/圆发送键。
- 原有测试若硬编码断言旧深色 `bg/accent/chatColor` 令牌数值，允许仅更新这些纯配色断言为新令牌值并同步补一条「正文/mine/强调色对比度 ≥4.5:1」断言；**严禁放松任何行为断言**（跳转、已读、回复目标、草稿、布局不重叠、GDI 安全）。Mac 同样不得改坏既有非配色行为测试。所有更改只在各自原独占文件内。
