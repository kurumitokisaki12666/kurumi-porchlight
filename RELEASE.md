## 选择下载包

- **tg-porchlight** 适合一个人收信和回信。
- **kurumi-porchlight** 适合站长运行本体 Bot，为多位用户分别启动私聊 Bot。

按系统选择 Linux amd64、Linux arm64 或 Windows amd64。每个版本提供 zip 和 tar.gz，内容相同。用 SHA256SUMS.txt 核对下载文件。解压后按包内 README.md 配置，无需安装 Go 或 Node.js。

## 本次变化

- 24 个选项中有六个共享相同的前两位，末两位也一样。只看局部字符无法直接确定答案，请核对完整六位。
- 保留三列八行、答对一次通过、答错换题及失败冷却。单次盲猜概率仍为 1/24。
- 从 v3.0.8 升级无数据库结构变化。

## 旧版升级

先停服并备份 .env 和整个数据目录，包括 SQLite 的 WAL 文件。平台版务必保留原 PLATFORM_SECRET 和各用户数据库。原 Node.js 服务需将 ExecStart 指向 Go 可执行文件。不要让两个进程同时轮询同一 Bot。回退时恢复旧程序、配置和完整数据备份。
