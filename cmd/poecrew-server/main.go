// Command poecrew-server runs the Crew server on its own, for hosting (Pi, Hetzner, Google, own device).
// The app contains the same server and starts it with "--server" for solo mode, so players need no second program.
package main

import "poecrew/server"

func main() { server.Main() }
