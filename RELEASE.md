## 选择下载包

- **tg-porchlight** 适合一个人收信和回信。
- **kurumi-porchlight** 适合站长运行本体 Bot，为多位用户分别启动私聊 Bot。

按系统选择 Linux amd64、Linux arm64 或 Windows amd64。每个版本提供 zip 和 tar.gz，内容相同。用 SHA256SUMS.txt 核对下载文件。解压后按包内 README.md 配置，无需安装 Go 或 Node.js。

## 本次变化

- 狂三本体用 /start 迎接初访和回访用户，用 /menu 直接管理分身。召唤、休息、唤醒和消散确认各有独立台词。
- 本体首次验证和 /reverify 改用彩色动态字符图，直接点按钮完成。旧表情题按钮失效，请重新取图。
- 两版主人欢迎页和设置页分开。无数据库表结构变化。

## 旧版升级

先停服并备份 .env 和整个数据目录，包括 SQLite 的 WAL 文件。平台版务必保留原 PLATFORM_SECRET 和各用户数据库。原 Node.js 服务需将 ExecStart 指向 Go 可执行文件。不要让两个进程同时轮询同一 Bot。回退时恢复旧程序、配置和完整数据备份。
