// Disposable application fixture. Only the greeting ports are published.
// The private readiness listener allows a short, self-clearing test failure.
package main

import (
	"fmt"
	"net"
	"net/http"
	"os"
	"runtime"
	"strings"
	"sync/atomic"
	"time"
)

func main() {
	id, e := os.ReadFile("/proc/sys/kernel/random/boot_id")
	if e != nil {
		panic(e)
	}
	greeting := runtime.GOARCH + "-" + strings.TrimSpace(string(id))
	fmt.Println(greeting)
	var until atomic.Int64
	go func() {
		panic(http.ListenAndServe(":18082", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/pause" && r.Method == "POST" {
				until.Store(time.Now().Add(40 * time.Second).Unix())
				fmt.Fprintln(w, greeting)
				return
			}
			if time.Now().Unix() < until.Load() {
				w.WriteHeader(503)
			}
			fmt.Fprintln(w, greeting)
		})))
	}()
	u, e := net.ListenPacket("udp4", ":18081")
	if e != nil {
		panic(e)
	}
	go func() {
		var b [64]byte
		for {
			n, a, e := u.ReadFrom(b[:])
			if e != nil {
				panic(e)
			}
			if string(b[:n]) == "hello" {
				u.WriteTo([]byte(greeting), a)
			}
		}
	}()
	panic(http.ListenAndServe(":18080", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Connection", "close")
		fmt.Fprintln(w, greeting)
	})))
}
