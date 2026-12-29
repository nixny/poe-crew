//go:build !windows

package main

import (
	"net"
	"os"
	"path/filepath"
	"strconv"
	"time"
)

func openDiscord(i int) (discordConn, error) {
	dir := os.TempDir()
	if d := os.Getenv("XDG_RUNTIME_DIR"); d != "" { // Linux
		dir = d
	}
	return net.DialTimeout("unix", filepath.Join(dir, "discord-ipc-"+strconv.Itoa(i)), time.Second)
}
