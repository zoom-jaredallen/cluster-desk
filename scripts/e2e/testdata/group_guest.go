// A paired test workload for security_groups.py. Each guest publishes a fixed
// greeting on five adjacent fixture ports and reports fresh replies from its
// paired Service. The middle three ports form the reviewed allowance.
package main

import (
	"fmt"
	"io"
	"net"
	"os"
	"runtime"
	"strings"
	"sync"
	"time"
)

var peer string // paired fixture ClusterIP supplied at build time
var mu sync.RWMutex
var report string

func must(err error) {
	if err != nil {
		panic(err)
	}
}
func serve(port string, identity string) {
	t, e := net.Listen("tcp4", ":"+port)
	must(e)
	u, e := net.ListenPacket("udp4", ":"+port)
	must(e)
	go func() {
		for {
			c, e := t.Accept()
			must(e)
			go func() {
				defer c.Close()
				c.SetDeadline(time.Now().Add(2 * time.Second))
				b := make([]byte, 32)
				if _, e := io.ReadFull(c, b); e == nil {
					fmt.Fprintf(c, "%s %s", identity, b)
				}
			}()
		}
	}()
	go func() {
		for {
			b := make([]byte, 32)
			n, a, e := u.ReadFrom(b)
			must(e)
			if n == 32 {
				u.WriteTo([]byte(identity+" "+string(b)), a)
			}
		}
	}()
}
func exchange(network, port, seq string) string {
	c, e := net.DialTimeout(network+"4", net.JoinHostPort(peer, port), time.Second)
	if e != nil {
		return "-"
	}
	defer c.Close()
	c.SetDeadline(time.Now().Add(time.Second))
	if _, e = c.Write([]byte(seq)); e != nil {
		return "-"
	}
	b := make([]byte, 128)
	n, e := c.Read(b)
	if e != nil || !strings.HasSuffix(string(b[:n]), " "+seq) {
		return "-"
	}
	return strings.TrimSuffix(string(b[:n]), " "+seq)
}
func main() {
	if net.ParseIP(peer) == nil {
		panic("missing paired service")
	}
	boot, e := os.ReadFile("/proc/sys/kernel/random/boot_id")
	must(e)
	identity := runtime.GOARCH + "-" + strings.TrimSpace(string(boot))
	for i := 0; i < 5; i++ {
		serve(fmt.Sprint(18080+i), identity)
	}
	status, e := net.Listen("tcp4", ":8080")
	must(e)
	go func() {
		for {
			c, e := status.Accept()
			must(e)
			c.SetDeadline(time.Now().Add(2 * time.Second))
			buf := make([]byte, 1024)
			c.Read(buf)
			mu.RLock()
			s := report
			mu.RUnlock()
			fmt.Fprintf(c, "HTTP/1.0 200 OK\r\nContent-Type: text/plain\r\nContent-Length: %d\r\n\r\n%s", len(s), s)
			c.Close()
		}
	}()
	for i := 1; ; i++ {
		seq := fmt.Sprintf("%032d", i)
		var wg sync.WaitGroup
		var replies [10]string
		for j := range replies {
			wg.Add(1)
			go func() {
				defer wg.Done()
				replies[j] = exchange([]string{"tcp", "udp"}[j/5], fmt.Sprint(18080+j%5), seq)
			}()
		}
		wg.Wait()
		mu.Lock()
		report = identity + " " + seq + " " + strings.Join(replies[:], " ") + "\n"
		mu.Unlock()
		time.Sleep(time.Second)
	}
}
