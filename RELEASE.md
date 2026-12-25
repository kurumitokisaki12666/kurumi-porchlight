## 选择下载包

- **tg-porchlight** 适合一个人收信和回信。
- **kurumi-porchlight** 适合站长运行本体 Bot，为多位用户分别启动私聊 Bot。

按系统选择 Linux amd64、Linux arm64 或 Windows amd64。每个版本提供 zip 和 tar.gz，内容相同。用 SHA256SUMS.txt 核对下载文件。解压后按包内 README.md 配置，无需安装 Go 或 Node.js。

## 本次变化

- 彩色动图改为八选一。访客、本体用户和 /reverify 都只需点一下完整答案。
- 保留换图和五分钟有效期。连续五次答错后冷却十分钟。申诉流程和数据库表结构不变。

## 旧版升级

先停服并备份 .env 和整个数据目录，包括 SQLite 的 WAL 文件。平台版务必保留原 PLATFORM_SECRET 和各用户数据库。原 Node.js 服务需将 ExecStart 指向 Go 可执行文件。不要让两个进程同时轮询同一 Bot。回退时恢复旧程序、配置和完整数据备份。
