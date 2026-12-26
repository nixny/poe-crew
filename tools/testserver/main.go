// Command testserver is the Crew server for trying things out: the one from the releases, with a stand-in for Discord that
// asks who you want to be. Never for a real crew: whoever reaches it can be anybody.
//
//	go run ./tools/testserver                       takes the settings of server/config.go; anyone may create a crew
//	go run ./tools/testserver code <server> <name>  prints a code that logs an app in there as <name>
//
// POECREW_OPERATORS=dev:<name> makes somebody an operator.
package main

import (
	"cmp"
	"fmt"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"

	"poecrew/server"
	"poecrew/server/discordtest"
)

func main() {
	if len(os.Args) == 4 && os.Args[1] == "code" {
		code, err := discordtest.Code(http.DefaultClient, os.Args[2], os.Args[3])
		if err != nil {
			log.Fatal(err)
		}
		fmt.Println(code)
		return
	}
	for k, v := range map[string]string{"POECREW_DISCORD_ID": "test", "POECREW_DISCORD_SECRET": "test", "POECREW_CREW_CREATE": "anyone"} {
		if os.Getenv(k) == "" {
			os.Setenv(k, v)
		}
	}
	// The browser goes there too, so it listens where the server does.
	host, _, _ := net.SplitHostPort(cmp.Or(os.Getenv("POECREW_LISTEN"), "127.0.0.1:"))
	l, err := net.Listen("tcp", net.JoinHostPort(host, "0"))
	if err != nil {
		log.Fatal(err)
	}
	if ip := net.ParseIP(host); host == "" || ip != nil && ip.IsUnspecified() {
		pub, _ := url.Parse(os.Getenv("POECREW_PUBLIC_URL"))
		host = "127.0.0.1"
		if pub != nil && pub.Hostname() != "" {
			host = pub.Hostname()
		}
	}
	_, port, _ := net.SplitHostPort(l.Addr().String())
	server.DiscordURL = "http://" + net.JoinHostPort(host, port)
	go http.Serve(l, discordtest.Handler())
	log.Printf("TEST SERVER: whoever reaches it can log in as anybody. Stand-in for Discord: %s", server.DiscordURL)
	server.Main()
}
