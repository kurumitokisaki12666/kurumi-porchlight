# kurumi-porchlight v3 · 狂三的刻刻帝

站长运行一个本体，用户各自绑定独立 Bot。Linux 下载 amd64 或 arm64 对应包。Windows x64 使用 kurumi-porchlight.exe，在程序目录打开终端配置和运行。长轮询只需出站访问 Telegram。本机反广告接口动态绑定回环地址，勿对外转发。

## 首次部署

1. 站长私聊 @BotFather 发 /newbot，填写名称及以 bot 结尾的用户名。把解压内容放在 /opt/porchlight-platform，复制 .env.example 为 .env。HOST_BOT_TOKEN 填本体 Token，ADMIN_ID 填站长数字 ID。
2. 使用 `openssl rand -hex 32` 或密码管理器生成 32 字节随机密钥，填入 PLATFORM_SECRET 并安全离线备份。此密钥用于 AES-256-GCM 加密，丢失后无法解密旧 Token。
3. MAX_TENANTS 默认 25，小机器可从 3 开始。每个分身独立运行。DATA_DIR 默认为 data。TENANT_MESSAGE_LOG=false 可关闭内容记录，TENANT_DISABLE_BROADCAST=true 可关闭广播。
4. CAS_API_KEY 仅填在本体 .env，留空时仅查 LOLS。本体按访客 ID 和来源共用缓存，分身仅获本机地址和随机令牌。外部请求使用容量 5、每秒补充 5 个令牌的限流桶。CAS 连续三次返回 401、403 或 429 会暂停 15 分钟并记录警告，LOLS 继续运行。
5. 在程序目录运行 `./kurumi-porchlight`，确认本体可用后 Ctrl+C 停止。Linux 常驻按下列方式部署，已有服务账号时跳过 useradd。

```sh
cd /opt/porchlight-platform
sudo useradd -r -U -s /usr/sbin/nologin porchlight
sudo install -d -m 700 -o porchlight -g porchlight data
sudo chown -R porchlight:porchlight data
sudo chown root:porchlight .env
sudo chmod 640 .env
sudo install -m 644 deploy/porchlight-platform.service /etc/systemd/system/
sudo systemctl daemon-reload
sudo systemctl enable --now porchlight-platform
sudo journalctl -u porchlight-platform -f
```

服务启用 ProtectSystem=strict，只有数据目录可写。自定义 DATA_DIR 时同步修改服务里的 ReadWritePaths 和 TMPDIR，并预先创建目录。

## 绑定、管理与验收

1. 私聊本体发送 /start 查看欢迎卡和剩余名额，点「叩响时之门」。从 24 个选项里点选与彩色动图完全一致的一串字符，一次点击即提交。看不清可换图，每张图五分钟内有效。
2. 验证后在 /menu 点「召唤我的分身」。向 @BotFather 创建另一个 Bot，关闭旧实例，发送 Token。本体尝试删除消息。服务器管理员能接触解密后的 Token 和聊天数据，请仅向信任的站长绑定。
3. 主人从访客入口打开分身，先发送 /start，再让另一个账号完成验证发送消息，回复来信检查回传。
4. 每人限一位分身。回访时 /start 查看欢迎卡，/menu 直接管理。可让分身休息、唤醒、更换 Token 或删除。删除确认只在五分钟内有效，取消或执行其他交互后需重新确认。

**重新验证**　在本体发送 /reverify 会直接收到新动态图和 24 个完整选项，仅重新验证自己，保留分身和数据。验证通过后有效三十天。答对一张即通过，答错自动换题。发图成功后 600 毫秒内的抢点也计为失败。累计五次失败需等待十分钟，换图和重新验证不能清除失败次数。重启后旧题失效，可重新取图。

站长在本体发送 /admin 查看状态和主人 ID。`/ban 123456` 封禁并停止分身，`/unban 123456` 解封后用户需自行唤醒。`/deltenant 123456` 永久删除分身和数据并释放名额，执行前核对 ID、备份。以下命令在自己的分身中使用。

<!-- INCLUDE:../shared/bot-usage.md -->

## 从旧版升级

执行 `sudo systemctl stop porchlight-platform` 并确认所有子进程退出。备份整个 .env 和 DATA_DIR。**保留原 PLATFORM_SECRET、data/platform.db、每个 `data/tenants/<ownerId>/bot.db` 和所有 WAL 相关文件**。将程序放到原工作目录，沿用配置，替换旧 Node.js 服务的 ExecStart 或安装上面的新服务文件。执行 daemon-reload 后启动，检查 /admin 的编号、状态和一次原分身收发。若解密失败，停服检查原密钥；回退时恢复旧程序、服务和完整数据备份。
