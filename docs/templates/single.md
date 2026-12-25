# tg-porchlight v3 · 单人版

下载与系统和处理器匹配的包，在解压目录运行。Linux 用 `uname -m` 查看架构，x86_64 对应 amd64，aarch64 对应 arm64。Windows x64 请把下文的 `./tg-porchlight` 换成 `.\tg-porchlight.exe`。程序使用长轮询，需要能访问 Telegram，无需入站端口。

## 建立私人信箱

1. 私聊官方 @BotFather，发送 /newbot，填写显示名和以 bot 结尾的用户名。妥善保存 Token，确保没有其他实例轮询。
2. 执行 `./tg-porchlight setup`。输入 Token 后给新 Bot 发 /start，核对并输入自己的数字 ID。ID 不一致或超时会退出，不写入配置。向导只新建 .env。也可复制 .env.example 为 .env 并直接填 BOT_TOKEN、ADMIN_ID。Linux 下执行 `chmod 600 .env`。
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

<!-- INCLUDE:../shared/bot-usage.md -->

## 从旧版升级

先停止旧进程或执行 `docker compose down`，备份 .env 和整个 data（包括 data/bot.db、-wal 和 -shm）。自定义 DB_PATH 时同时备份对应目录。保留原配置，将新版文件放入原工作目录。原 systemd 服务要把 ExecStart 换成新二进制路径，或安装上面的服务文件后重载、重启。Docker 用户按上文重建。无需 npm 安装或重新 setup。用 /stats 和 /words 核对旧记录并测试往返。回退时停服并恢复旧程序、服务配置和完整数据备份。
