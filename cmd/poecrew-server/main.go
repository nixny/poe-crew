// Command poecrew-server runs the Crew server on its own, for hosting (Pi, Hetzner, Google, own device).
// The app contains the same server and starts it with "--server" for solo mode, so players need no second program.
package main

import (
	"fmt"
	"os"
	"slices"

	"poecrew/server"
)

func main() {
	// A word it does not know must not start a server, with a data folder wherever one happens to be ("version" did).
	if len(os.Args) > 1 && !slices.Contains([]string{"--version", "-version", "import-v1"}, os.Args[1]) {
		fmt.Fprintf(os.Stderr, "unknown argument %q\nwithout one it runs the server (settings: POECREW_... variables); --version; import-v1\n", os.Args[1])
		os.Exit(2)
	}
	server.Main()
}
