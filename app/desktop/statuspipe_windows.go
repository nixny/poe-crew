package main

import (
	"strconv"
	"time"

	"github.com/tailscale/go-winio"
)

func openDiscord(i int) (discordConn, error) {
	wait := time.Second
	return winio.DialPipe(`\\.\pipe\discord-ipc-`+strconv.Itoa(i), &wait)
}
