# Together 房间服务

0.1.0 正式版内置公网服务。房主创建房间后，来宾粘贴 10 位令牌即可下载、校验并打开房主当前文档的可编辑副本。下列 Node 服务用于自行托管，正式公共地址运行相同房间协议的 Worker。

## 公网实现

`hosted/worker.mjs` 使用 D1 保存有效房间，图层属性、成员和讨论存入同一房间的状态。多端同时写入时按版本有条件提交，只有成功提交才回复成功。文件储存在私有 R2 桶，以房间凭据下载，单文件限 64 MiB。房主关闭时删除文件与房间记录。房主失联 120 秒后所有请求均拒绝旧会话，下次建房时批量清理已过期记录。公网服务运营端可以读取协作数据。客户端仅在本机访问 Affinity。服务支持匿名创建，进入与结束房间各自需要不同的随机凭据。生产配置位于发布包 Info.plist 的 TogetherRoomService 字段。

在工程根目录运行 `node tests/live-hosted-room.mjs https://affinity-together-rooms.opalgown128.chatgpt.site` 可使用合成图层做公网并发回归，测试会关闭自己创建的房间。可用 `TOGETHER_TEST_PUBLIC_RELAY` 给真实双文档宿主测试指定公网地址。

## 更新内置服务

Sites 项目标识与 D1、R2 绑定在 `hosted/.openai/hosting.json`。复用此项目和它的稳定域名。源代码包包含 Worker、迁移和共享协议。发布工作目录保留 `core/room-state.mjs`、`core/document-protocol.mjs`、`core/operations.mjs`、`relay/board.mjs` 和 `relay/hosted/worker.mjs` 的相对位置，将上述 manifest 放到根目录的 `.openai/hosting.json`，并把 `hosted/drizzle` 放到根目录的 `drizzle`。执行以下构建，随后通过 Sites 向同一项目发布。

```sh
bun build ./relay/hosted/worker.mjs --target browser --format esm --outfile dist/server/index.js
```

## 部署所需条件

部署者需要一台双方可访问、允许 HTTPS 入站的服务器、域名及受系统信任的 TLS 证书，Node.js 22 或更新版本，以及保持进程运行的方式。部署和域名/服务器费用由部署者安排。本实现没有注册账户、上传项目或自动申请证书的动作。

可使用已有 HTTPS 反向代理，将整个路径（含前缀）转给回环上的 Node 服务。例如服务对外地址是 `https://your-domain.example/together`：

```sh
TOGETHER_PUBLIC_URL=https://your-domain.example/together \
TOGETHER_BIND=127.0.0.1 TOGETHER_PORT=8787 \
node relay/server.mjs
```

代理需保留 `/together` 前缀，将 `/together/health`、`/together/together/v1` 和 `/together/rooms/*/together/v1` 原样转发至 `http://127.0.0.1:8787`。还需转发 `/together/rooms/*/document` 的二进制 PUT 和 GET（最大 64 MiB）。允许 JSON POST（最大 2 MiB），代理响应超时至少 10 秒；客户端单次房间请求超时为 4.5 秒。房间以短请求轮询交换数据，无需 WebSocket、SSE 或粘性升级。

也可直接由 Node 提供 TLS，使用部署者已持有的证书和私钥：

```sh
TOGETHER_PUBLIC_URL=https://your-domain.example \
TOGETHER_BIND=0.0.0.0 TOGETHER_PORT=443 \
TOGETHER_TLS_CERT=/absolute/path/fullchain.pem \
TOGETHER_TLS_KEY=/absolute/path/privkey.pem \
node relay/server.mjs
```

示例域名仅作配置说明，不能供客户端加入。不要在客户端关闭证书校验；自签证书仅用于测试，测试会把专用证书加入子进程的信任集。

## 客户端设置与验证

若分发自托管版本，构建前将 native/Info.plist 的 TogetherRoomService 设为自己的 HTTPS 地址。房主创建房间，应用生成十位区分大小写的令牌。协作者只需打开 Affinity 并粘贴令牌，无需再输入服务地址。两端仍只访问各自的本机 Affinity MCP。

健康端点为配置根地址加 `/health`，返回 `{"service":"together-relay","protocolVersion":1}`。必须从部署服务器外的普通网络验证健康端点，然后用两台不同网络的 Mac 进行实际建房、入房、移动写回和结束房间验收。健康检查本身不能证明文档协作成功。

已有 AT1 局域网或 AT2 公网令牌仍按旧流程加入，需要匹配的本地文档；内部 Session API 也保留 `transport:"direct"`。公网建房缺少有效服务配置时会提示更新客户端，绝不退回一个看似可公网加入的本机令牌。

## 房间与数据

房间包括图层属性、成员、光标、基线摘要和讨论文字，仅存于服务内存。文档文件和预览图片不传到中继；预览只发送摘要。服务运营者可读取房间元数据和讨论，应使用双方信任的服务。

每房最多 8 人，默认最多 100 个同时存在的房间。只有房主的会话能维持房间寿命；房主明确离开立即删除房间，异常断网/退出后 120 秒没有房主请求即过期，清理周期不超过 30 秒，任何请求也会触发到期清理。访客心跳不能延长房间寿命。退出遇到断网时，客户端会停止本地协作，远端依靠到期机制清理。重启服务会结束所有房间与讨论。此版本不含持久化、账户配额或多进程共享；应以一个 Node 进程承载此端点。

令牌是入场凭据，持有人可加入并编辑；房主结束权限使用另一个不写入邀请的凭据。房间仍校验文档基线和修改前值。两个客户端修改同一属性冲突时暂停受影响端；检查恢复必须实际连通房间并读取正确文档、成功核对/写回后才能成功。

## 已完成验证

`node --test tests/relay.test.mjs` 启动独立中继、实际 TLS 反向代理和两个独立客户端进程。客户端禁止 `net.Server.listen`，证明此路径无需客户端入站。测试覆盖双向图层写回、并发回复、错令牌、基线、房主关房、模拟时钟到期、950 ms 延迟、断开连接、回执丢失后去重、真实检查恢复、读取/写入慢阶段和取消连接。所有网络仅在回环运行，没有上传数据或暴露公网。

以上测试为自动化本地回归；公开部署另以 live-hosted-room.mjs 和实际客户端验证。
