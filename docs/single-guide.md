# tg-porchlight v3 · 单人版

下载与系统和处理器匹配的包，在解压目录运行。Linux 用 `uname -m` 查看架构，x86_64 对应 amd64，aarch64 对应 arm64。Windows x64 请把下文的 `./tg-porchlight` 换成 `.\tg-porchlight.exe`。程序使用长轮询，需要能访问 Telegram，无需入站端口。

## 建立私人信箱

1. 私聊官方 @BotFather，发送 /newbot，填写显示名和以 bot 结尾的用户名。妥善保存 Token，确保没有其他实例轮询。
2. 执行 `./tg-porchlight setup`。输入 Token 后给新 Bot 发 /start，核对并输入自己的数字 ID。向导只新建 .env。也可复制 .env.example 为 .env 并直接填 BOT_TOKEN、ADMIN_ID。Linux 下执行 `chmod 600 .env`。
3. 如有 Combot CAS 密钥，在 .env 写入 CAS_API_KEY，留空也能使用 LOLS。DB_PATH 默认 data/bot.db。MESSAGE_LOG=false 只存元数据，DISABLE_BROADCAST=true 禁用广播。启用时用 `/broadcast 内容` 预览人数后确认。
4. 执行 `./tg-porchlight`，主人发 /menu。另一账号发「你好」并验证，主人回复来信，确认访客收到。Ctrl+C 停止。

## Linux 常驻或 Docker

把解压内容放到 /opt/tg-porchlight。以具有 sudo 权限的用户执行，已存在服务账号时跳过 useradd。确认 deploy/tg-porchlight.service 里的路径正确。

```sh
cd /opt/tg-porchlight
sudo useradd -r -U -s /usr/sbin/nologin porchlight
sudo install -d -m 700 -o porchlight -g porchlight data
sudo chown -R porchlight:porchlight data
sudo chown root:porchlight .env
sudo chmod 640 .env
sudo install -m 644 deploy/tg-porchlight.service /etc/systemd/system/
sudo systemctl daemon-reload
sudo systemctl enable --now tg-porchlight
sudo journalctl -u tg-porchlight -f
```

也可使用 Linux 包自带的 Dockerfile，在与程序架构匹配的 Docker 主机上准备 .env，执行 `mkdir -p data`、`docker compose up -d --build` 和 `docker compose logs -f`。保留 ./data 挂载。不要同时启动系统服务。

## 主人和访客如何使用

**接收与回复**　主人先私聊机器人发送 /start，再用 /menu 打开面板。访客直接发消息即可。首次联系会看到验证题，按提示选算术结果、表情或真人按钮。答错可换题，累计两次点击诱导跳过验证的按钮会被自动封禁。验证通过后，机器人会补送暂存的消息。主人在 Telegram 中选中访客名片或消息，点「回复」再发文字或图片。多位访客同时来信时，先核对回复对象。

**回复引用**　双方在 Telegram 中回复具体消息时，机器人会在对方会话里关联对应消息。可选中原文片段引用，最多保留 1024 个 UTF-16 单位和对应格式。若 Telegram 拒绝引用，机器人会去掉片段并保留回复关系重试一次。回复访客名片仍能回信，访客回复没有映射的旧消息时按普通消息转发。主人侧找不到收件人时请改为回复名片。

**过滤与观察期**　用 /words 查看屏蔽词，用 `/addword 示例词` 添加，误拦时用 `/delword 示例词` 删除。命中屏蔽词的消息会被拦截。用 /autoban 查看自动封禁规则。默认观察前 3 条通过的消息，含外链、@ 提及或手机号的内容可能进入审核。核对后点放行、信任或封禁。待审消息暂存在内存，重启前先处理。

**访客管理**　回复访客消息发送 /ban 封禁，或用 `/unban 123456` 解封。/trust 可让熟悉的访客免受屏蔽词、观察期和限流影响，/untrust 取消信任。回复消息发送 `/note 老朋友` 添加备注，用 `/find 老朋友` 查找。

**面板与自动回复**　在 /menu 里查看统计、管理屏蔽词，或在设置里切换验证题型和离开提示。按提示输入内容，/cancel 退出输入。发送 `/ar add 营业时间 | 工作日 9 点到 18 点`，访客提到「营业时间」就会收到答复，主人仍能收到来信。/ar list 查看编号，`/ar del 1` 删除第 1 号规则。

**备份与隐私**　主人发送 /backup 获取当前私聊数据库的在线备份。文件可能含聊天内容、访客 ID 和封禁记录，请加密保存，避免转发。默认保存聊天内容 90 天，清理过期内容后仍保留元数据。

## 反广告强度

主人发送 /menu，点击「🛡️ 反广告强度」循环切换，选择立即保存。信任的访客始终免查。其他防护（人机验证、屏蔽词等）各自独立。

| 档位 | 查询对象 | 处理 |
| --- | --- | --- |
| 关闭 | 无 | 不查询外部反广告库 |
| 宽松 | 未验证访客 | 单库命中直接送主人审核，即使普通观察期已关闭。双库命中拦截 |
| 标准（默认） | 未验证访客 | 任一命中即拦截 |
| 严格 | 包括已验证的访客 | 任一命中即拦截 |

拦截不会自动永久封禁。每位被拦截的访客每 24 小时最多触发一次拦截通知。确认误判时可点「✅ 信任并放行」，重启后或按钮过期可用 `/trust 数字ID` 并请访客重发。审核使用内存暂存，最长 24 小时。

默认向 LOLS 发送访客数字 ID。配置 CAS_API_KEY 后并行查询 Combot CAS。两方都不会收到消息正文。每次 HTTP 请求最多等待 3 秒，命中缓存 30 天，明确未命中缓存 7 天。超时、拒绝访问或响应异常不记为正常，其他来源的有效命中仍生效。所有来源均无结论时继续常规验证。旧配置 ENABLE_CAS=false 会将首次升级的强度初始化为关闭，之后以面板设置为准。

## 按类别管理屏蔽词

主人发 /words，点「📂 预设词组」。虚拟货币、博彩棋牌、兼职刷单、引流推广、成人广告、灰黑产、诈骗话术和英文广告共 359 个预设词。点击分类立即切换，可全部开启或全部关闭。新库默认全开，首次建库配置 DEFAULT_WORDS=false 时全关。

- 发送 `/delword usdt` 排除单个预设词。此后关闭再打开分类，排除仍然有效。「重置预设词组」会开启全部分类并清空排除记录。
- 发送 `/addword usdt` 可额外保留同名自定义词，它不会随分类开关或重置而消失。如需彻底停止匹配，请同时排除预设词，在 /words 中点「移除自定义」删除同名条目。
- 升级前备份数据库。旧版已预置的库会把缺少的预设词记为已排除。旧版相同拼写只有一行，无法区分来源，迁移时按预设处理；如需独立保留请升级后再用 /addword 添加。

## 申诉和静默封禁

反广告库拦截后，访客每 10 分钟最多收到一次「📝 申请解封」提示。主人手动封禁、屏蔽词自动封禁和普通观察期审核均不适用。完成算术或找图后，须在 30 分钟内提交一条 1 到 500 字的文字说明。答题通过只允许提交申诉。每人限提交一次。申诉内容和结果会保存在数据库，文字中请勿填写密码或其他敏感信息。

主人可在审批卡上操作，或发送 /appeals 找回待处理卡片。「通过并加信任」将访客加入信任名单。「仅本次放行」只免除下一条私聊的反广告检查，仍需通过常规验证、屏蔽词和观察期检查。请访客重新发送来信。「驳回」后不能再次申请。普通 /unban 只解除本地封禁，不会增加反广告豁免。

在 /menu 里可独立切换「允许申诉」（默认开）和「静默封禁」（默认关）。关闭申诉后不再发申请提示，已提交的记录仍可审核。开启静默封禁后，屏蔽词命中次数达到自动封禁阈值的那一次不通知双方，主人仍可在 /banned 查看记录。

## 从旧版升级

先停止旧进程或执行 `docker compose down`，备份 .env 和整个 data（包括 data/bot.db、-wal 和 -shm）。自定义 DB_PATH 时同时备份对应目录。保留原配置，将新版文件放入原工作目录。原 systemd 服务要把 ExecStart 换成新二进制路径，或安装上面的服务文件后重载、重启。Docker 用户按上文重建。无需 npm 安装或重新 setup。用 /stats 和 /words 核对旧记录并测试往返。回退时停服并恢复旧程序、服务配置和完整数据备份。
