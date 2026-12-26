// Command testserver is the Crew server for trying things out: the one from the releases, with a stand-in for Discord that
// asks who you want to be. Never for a real crew: whoever reaches it can be anybody.
//
//	go run ./tools/testserver                          takes the settings of server/config.go; anyone may create a crew
//	go run ./tools/testserver code <server> <name>     logs <name> in there and prints the code to type into an app,
//	go run ./tools/testserver token <server> <name>    an app's token (Authorization: Bearer ...)
//	go run ./tools/testserver session <server> <name>  or a browser's cookie
//
// The same name is always the same person. POECREW_OPERATORS=dev:<name> makes one an operator. A script that plays the
// browser itself adds &name=<name> to the address the server sends it to.
package main

import (
	"cmp"
	"fmt"
	"log"
	"net"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"os"

	"poecrew/server"
	"poecrew/server/discordtest"
)

func main() {
	if as := map[string]func(*http.Client, string, string) (string, error){"code": discordtest.Code, "token": discordtest.Token, "session": session}; len(os.Args) == 4 && as[os.Args[1]] != nil {
		out, err := as[os.Args[1]](http.DefaultClient, os.Args[2], os.Args[3])
		if err != nil {
			log.Fatal(err)
		}
		fmt.Println(out)
		return
	}
	for k, v := range map[string]string{"POECREW_DISCORD_ID": "test", "POECREW_DISCORD_SECRET": "test", "POECREW_CREW_CREATE": "anyone"} {
		if os.Getenv(k) == "" {
			os.Setenv(k, v)
		}
	}
	listen, public := standIn(cmp.Or(os.Getenv("POECREW_LISTEN"), "127.0.0.1:"), os.Getenv("POECREW_PUBLIC_URL"))
	l, err := net.Listen("tcp", net.JoinHostPort(listen, "0"))
	if err != nil {
		log.Fatal(err)
	}
	_, port, _ := net.SplitHostPort(l.Addr().String())
	server.DiscordURL = "http://" + net.JoinHostPort(public, port)
	go http.Serve(l, discordtest.Handler())
	log.Printf("TEST SERVER: whoever reaches it can log in as anybody. Stand-in for Discord: %s", server.DiscordURL)
	server.Main()
}

// standIn is where the stand-in listens and where a browser finds it: the same places as the server.
func standIn(listen, publicURL string) (host, public string) {
	host, _, _ = net.SplitHostPort(listen)
	if ip := net.ParseIP(host); host != "" && (ip == nil || !ip.IsUnspecified()) {
		return host, host
	}
	if u, err := url.Parse(publicURL); err == nil && u.Hostname() != "" {
		return host, u.Hostname()
	}
	return host, "127.0.0.1"
}

func session(_ *http.Client, server, name string) (string, error) {
	jar, _ := cookiejar.New(nil)
	if err := discordtest.Browser(&http.Client{Jar: jar}, server, name); err != nil {
		return "", err
	}
	at, err := url.Parse(server)
	if err != nil || len(jar.Cookies(at)) != 1 {
		return "", fmt.Errorf("no cookie from %s: %v", server, err)
	}
	return jar.Cookies(at)[0].String(), nil
}
