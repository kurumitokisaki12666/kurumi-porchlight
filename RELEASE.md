## 选择下载包

- **tg-porchlight** 适合一个人收信和回信。
- **kurumi-porchlight** 适合站长运行本体 Bot，为多位用户分别启动私聊 Bot。

按系统选择 Linux amd64、Linux arm64 或 Windows amd64。每个版本提供 zip 和 tar.gz，内容相同。用 SHA256SUMS.txt 核对下载文件。解压后按包内 README.md 配置，无需安装 Go 或 Node.js。

## 本次变化

- 用 Go 统一两个版本，共用私聊核心。支持双向回复引用，收到 Telegram 表情事件后可同步一个标准表情或取消回应。普通私聊可能收不到事件。
- 普通访客通过彩色动态图和字符按钮验证。支持退格、换图和失败冷却。
- 加入双源反广告、八类屏蔽词、私聊申诉和静默封禁。平台版共享反广告缓存。

## 旧版升级

先停服并备份 .env 和整个数据目录，包括 SQLite 的 WAL 文件。平台版务必保留原 PLATFORM_SECRET 和各用户数据库。原 Node.js 服务需将 ExecStart 指向 Go 可执行文件。不要让两个进程同时轮询同一 Bot。回退时恢复旧程序、配置和完整数据备份。
