package main

import (
	"fmt"
	"os"
	"porchlight/internal/core"
	"porchlight/internal/platform"
	"porchlight/internal/tg"
)

func run() int {
	ctx, cancel := tg.Context()
	defer cancel()
	if len(os.Args) > 1 && os.Args[1] == "--worker" {
		if os.Getenv("ANTISPAM_API_URL") == "" || os.Getenv("ANTISPAM_INTERNAL_TOKEN") == "" {
			return 2
		}
		go func() { var p [1]byte; os.Stdin.Read(p[:]); cancel() }()
		return core.Run(ctx)
	}
	if tg.Load() != nil {
		fmt.Println("无法读取 .env")
		return 2
	}
	return platform.Run(ctx)
}
func main() { os.Exit(run()) }
