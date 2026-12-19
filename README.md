# 狂三的刻刻帝 · 分身托管（Kurumi Porchlight）

> 啊啦，欢迎来到刻刻帝的影子之中。

时崎狂三主题的 Telegram 私聊机器人多租户托管平台。平台机器人是**狂三本体**，
每位用户把自己在 @BotFather 建的机器人 Token 交给本体，它便成为本体的一位
**分身**（分身 No.1、No.2……），在站长服务器上替主人守着私聊的门：
访客私聊分身、过人机验证后消息转发给主人，主人在分身里回复即可回信。

分身运行时复用 [tg-porchlight](https://github.com/kurumitokisaki12666/tg-porchlight)
v1.5.1 原代码（`tenant-runtime/`，逻辑未改）：访客验证、封禁、屏蔽词、
观察期审核、防刷屏限流、信任白名单、关键词自动回复、管理面板一应俱全。

## 定位变更说明

原 [tg-porchlight](https://github.com/kurumitokisaki12666/tg-porchlight) 是
**个人版**双向私聊机器人：一个站长、一个机器人，自己部署自己用，仓库仍在、
继续作为个人版维护（现定位「狂三的分身守门人」）。

本仓库是它的**平台化**版本，定位已改：不再是某一个人的私聊机器人，而是
**本体 + 分身托管**——平台机器人是时崎狂三本体，其他所有被托管的机器人
都是她的分身。任何用户过人机验证后绑定自己在 @BotFather 建的机器人 Token，
即可在站长服务器上得到一个专属私聊机器人分身，无需自己有服务器。
审查/自检本仓库时请按这个新定位理解：`src/` 是本体与平台层，
`tenant-runtime/` 是每个分身实际运行的个人版代码。

## 用户使用流程

1. 打开本体机器人，发送 `/start`
2. 完成人机验证（算术四选一/表情找图两题型 mix，不设蜜罐陷阱按钮——太明显，脚本一眼看穿；普通答错自动换题、累计 5 次锁定 10 分钟；通过后 30 天内有效。分身里的访客验证仍是 porchlight 原版三题型）
3. 点「🕰 召唤我的分身」，按引导去 @BotFather 用 `/newbot` 建自己的机器人
4. 把 BotFather 给的 Token 发给本体（本体收到后会立刻删除那条消息）
5. 分身立刻苏醒上线，得到自己的分身编号；把分身链接发给访客即可

菜单里可查看「我的分身」（编号/状态）、让分身休息（停用）、唤醒（启用）、
更换 Token、消散分身（删除，二次确认并清除该分身全部数据）。
每人限召唤 1 个分身；同一机器人不能被两人绑定。

## 架构

```
本体机器人 (src/host.js, grammy 长轮询)
  ├─ 人机验证 / 绑定 / 单消息面板菜单 / 站长管理 (/admin, /ban, /unban, /deltenant, /reverify)
  ├─ 平台库 data/platform.db (SQLite: 用户/验证/租户, Token 只存密文)
  └─ 监督进程 (src/supervisor.js)
       ├─ 分身 No.1 子进程 tenant-runtime/src/index.js
       │    env: BOT_TOKEN / ADMIN_ID=主人 / DB_PATH=data/tenants/<主人>/bot.db
       ├─ 分身 No.2 子进程 …
       └─ 崩溃退避重启; Token 被吊销(401)则停下并通知主人
```

- 每分身一个独立子进程 + 独立 SQLite + 独立日志（`data/tenants/<主人ID>/`），互不干扰
- 平台重启后自动唤醒所有启用中的分身
- 单分身内存约 64MB；默认上限 25 个（`MAX_TENANTS`），满额时给用户明确提示

## 站长部署

要求 Node.js ≥ 18。以下以部署在 `/opt/porchlight-platform` 为例：

```bash
cd /opt/porchlight-platform
npm install
cp .env.example .env   # 然后编辑 .env
```

`.env` 四项：

| 变量 | 说明 |
|---|---|
| `HOST_BOT_TOKEN` | 本体机器人 Token：在 @BotFather 新建一个机器人（名字/用户名自定，如「时崎狂三·本体」）后得到 |
| `ADMIN_ID` | 站长 Telegram 数字 ID，可用 `/admin`、`/ban`、`/unban` |
| `PLATFORM_SECRET` | 加密分身 Token 的密钥材料，服务器上随机生成，如 `node -e "console.log(require('crypto').randomBytes(32).toString('hex'))"`；**不要外传、不要更换**，换了已绑分身 Token 全部解不开 |
| `MAX_TENANTS` | 分身上限，默认 25 |

`.env` 权限设为 600。启动：

```bash
node src/index.js
# 或 systemd:
cp deploy/porchlight-platform.service /etc/systemd/system/
systemctl daemon-reload
systemctl enable --now porchlight-platform
journalctl -u porchlight-platform -f
```

配置不全或本体 Token 无效时，程序会干净退出并说明原因，不会拉起任何分身。

## 安全与信任说明

- **Token 托管是信任关系**：分身 Token 以 AES-256-GCM 加密存放在站长服务器，
  密钥只在服务器 `.env`（且子进程采用最小环境变量白名单，不透传 `PLATFORM_SECRET` 与 `HOST_BOT_TOKEN`）；但站长在技术上仍可控制分身（发消息、看访客记录）。访客聊天记录默认留存 90 天（可通过 `TENANT_MESSAGE_LOG=false` 关闭），绑定前本体已向用户明示，不同意请勿绑定。
- 用户随时可在 @BotFather 吊销 Token，吊销后托管立即失效，平台会停下该分身并通知主人。
- 收到 Token 的消息（含编辑消息）会被本体尝试删除；主进程错误与分身按行日志均会对 Token 正则脱敏，分身日志达 5 MB 自动轮转，单分身限制堆内存上限（160 MB）。
- 防刷：两题型人机验证 + 失败锁定 + 换题限频（60 秒 15 次）、绑定尝试限流（10 分钟 10 次）、SQLite 事务原子配额上限、每人限 1 个分身、站长可 `/ban` 封禁或 `/deltenant` 强制清除数据并释放名额（可选 `TENANT_DISABLE_BROADCAST=true` 关闭分身群发）。
- 有人拿分身干坏事时封的是他的机器人，但服务器 IP 是站长的，请善用封禁开关。

## 扩容说明

当前为「一分身一进程」，25 个分身约占 1.6GB 内存，适合小规模。
用户量再大时可改单进程多机器人架构（需把 tenant-runtime 的全局 config/db
改为实例化），或调高 `MAX_TENANTS` 并给服务器加内存。

## 开发

```bash
npm install
npm test        # 加密/Token 校验/验证题/绑定去重限绑/分身编号，getMe 用 mock
```

目录：`src/` 平台代码，`tenant-runtime/` 分身运行时（tg-porchlight 原代码），
`test/` 测试，`deploy/` systemd unit。

## 与 tg-porchlight 的关系

- [tg-porchlight](https://github.com/kurumitokisaki12666/tg-porchlight)：个人版，
  一个机器人自部署；分身运行时代码源自于此。
- 本仓库 kurumi-porchlight：平台版，本体托管多个用户的分身；
  分身功能随 tg-porchlight 演进同步。

## 许可证

GPL-3.0-only，见 [LICENSE](LICENSE)。时崎狂三为《约会大作战》角色，
本项目为粉丝自制，与官方无关。
