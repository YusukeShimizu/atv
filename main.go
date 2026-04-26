package main

import (
	"context"
	"os"

	"github.com/YusukeShimizu/atv/internal/atv"
)

func main() {
	os.Exit(atv.Run(context.Background(), os.Args[1:], atv.OSDeps{
		Env:    os.Getenv,
		Stdout: os.Stdout,
		Stderr: os.Stderr,
	}))
}
