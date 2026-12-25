## 选择下载包

- **tg-porchlight** 适合一个人收信和回信。
- **kurumi-porchlight** 适合站长运行本体 Bot，为多位用户分别启动私聊 Bot。

按系统选择 Linux amd64、Linux arm64 或 Windows amd64。每个版本提供 zip 和 tar.gz，内容相同。用 SHA256SUMS.txt 核对下载文件。解压后按包内 README.md 配置，无需安装 Go 或 Node.js。

## 本次变化

- 八选一答对即通过，答错直接换图。过快抢点也计为失败，累计五次暂停十分钟。单题仍有八分之一的随机猜中概率。
- 修复访客重启后冷却失效、申诉旧按钮干扰新题和标准模式一次性放行范围过大的问题。
- 单人版及分身的 bot.db 自动补齐两个验证字段。已有验证状态保留，平台库不变。

## 旧版升级

先停服并备份 .env 和整个数据目录，包括 SQLite 的 WAL 文件。平台版务必保留原 PLATFORM_SECRET 和各用户数据库。原 Node.js 服务需将 ExecStart 指向 Go 可执行文件。不要让两个进程同时轮询同一 Bot。回退时恢复旧程序、配置和完整数据备份。
