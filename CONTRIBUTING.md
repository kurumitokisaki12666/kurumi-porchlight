# 本地构建与验收

使用 Go 1.26 或更新版本。发布脚本在 Linux 上使用 Bash、sed、grep、diff、tar、zip、unzip 和 sha256sum。运行时不需要 Go、Node.js 或 C 库。仅竞态检测需启用 CGO 并安装 C 编译器。

```sh
go mod download
go vet ./...
go test ./...
go test -race ./...
scripts/docs.sh
scripts/check-brand-isolation.sh
scripts/release.sh
scripts/smoke.sh
```

单独构建可用 `CGO_ENABLED=0 go build -trimpath -o tg-porchlight ./cmd/single` 和 `CGO_ENABLED=0 go build -trimpath -o kurumi-porchlight ./cmd/platform`。发布前同步 VERSION、README 的版本化下载地址和 CHANGELOG。测试使用临时库和模拟 HTTP，不需要真实 Token。仅在 Linux amd64 启动解压后的程序进行缺配置检查，其他架构核对文件和校验和。

平台端到端测试用测试二进制启动独立子进程。Telegram 和名单查询被重定向到本地测试服务，内部反广告通信走真实回环端口。模拟逻辑仅位于 _test.go 文件。不要把服务密钥写入测试代码。
