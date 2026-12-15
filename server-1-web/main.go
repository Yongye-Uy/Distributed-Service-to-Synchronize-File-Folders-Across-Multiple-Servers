package main

import (
	"embed"
	"io/fs"
	"log"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"time"
)

//go:embed static
var assets embed.FS

func main() {
	coordinatorURL := os.Getenv("COORDINATOR_URL")
	if ip := os.Getenv("COORDINATOR_IP"); coordinatorURL == "" && ip != "" {
		if net.ParseIP(ip) == nil {
			log.Fatal("COORDINATOR_IP must be an IP address without a port.")
		}
		coordinatorURL = "http://" + net.JoinHostPort(ip, "8080")
	}
	target, err := url.Parse(coordinatorURL)
	if err != nil || target.Host == "" || (target.Scheme != "http" && target.Scheme != "https") {
		log.Fatal("Set COORDINATOR_IP to the API server's private IP or set COORDINATOR_URL.")
	}
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.DialContext = (&net.Dialer{Timeout: 5 * time.Second}).DialContext
	transport.ResponseHeaderTimeout = 60 * time.Second
	proxy := &httputil.ReverseProxy{
		Rewrite: func(r *httputil.ProxyRequest) {
			r.SetURL(target)
		},
		Transport: transport,
		ErrorHandler: func(w http.ResponseWriter, r *http.Request, err error) {
			log.Printf("Coordinator proxy: %v", err)
			w.Header().Set("Content-Type", "application/json")
			w.Header().Set("Cache-Control", "no-store")
			w.WriteHeader(http.StatusBadGateway)
			w.Write([]byte(`{"error":"The coordinator is unavailable."}`))
		},
	}
	static, err := fs.Sub(assets, "static")
	if err != nil {
		log.Fatal(err)
	}
	mux := http.NewServeMux()
	mux.Handle("/api/", proxy)
	staticFiles := http.FileServerFS(static)
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-cache")
		staticFiles.ServeHTTP(w, r)
	})
	address := os.Getenv("HTTP_ADDR")
	if address == "" {
		address = "127.0.0.1:8000"
	}
	server := &http.Server{
		Addr: address, Handler: mux,
		ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 45 * time.Second,
		WriteTimeout: 70 * time.Second, IdleTimeout: time.Minute,
	}
	log.Printf("Web app listening at %s", address)
	log.Fatal(server.ListenAndServe())
}
