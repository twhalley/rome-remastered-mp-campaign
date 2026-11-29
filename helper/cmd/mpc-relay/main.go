// mpc-relay runs the save relay. Put it behind a TLS-terminating proxy.
package main

import (
	"flag"
	"log"
	"net/http"
	"time"

	"github.com/twhalley/rome-remastered-mp-campaign/helper/internal/relay"
)

func main() {
	addr := flag.String("listen", "127.0.0.1:8643", "address to listen on")
	flag.Parse()

	srv := &http.Server{
		Addr:              *addr,
		Handler:           relay.New(relay.DefaultOptions()),
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       60 * time.Second,
		WriteTimeout:      60 * time.Second,
		MaxHeaderBytes:    16 << 10,
	}
	log.Printf("mpc-relay listening on %s", *addr)
	log.Fatal(srv.ListenAndServe())
}
