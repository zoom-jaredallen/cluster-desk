// Command guestfixture reads the isolated two-guest application's status page.
// Only use it during a controlled directional test with both listeners healthy.
package main

import (
	"encoding/json"
	"errors"
	"io"
	"log"
	"net/http"
	"net/netip"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"
)

type pin struct {
	Observation string
	Reader, Web string
	Since       int64
}
type check struct {
	Expected bool `json:"expected"`
	Observed bool `json:"observed"`
}
type measurement struct {
	Before string  `json:"before"`
	After  string  `json:"after"`
	At     int64   `json:"at"`
	Source string  `json:"source"`
	Checks []check `json:"checks"`
}

func parse(p pin, line string, now int64) (measurement, error) {
	invalid := errors.New("incomplete, stale or mismatched guest result")
	reader, e1 := netip.ParseAddr(p.Reader)
	web, e2 := netip.ParseAddr(p.Web)
	if e1 != nil || e2 != nil || !reader.Is4() || !web.Is4() || reader == web || !regexp.MustCompile("^[0-9a-f]{64}$").MatchString(p.Observation) {
		return measurement{}, invalid
	}
	stamp, rest, _ := strings.Cut(strings.TrimSpace(line), " ")
	at, err := strconv.ParseInt(stamp, 10, 64)
	if err != nil || p.Since <= 0 || at <= p.Since || at > now || now-at > 30 {
		return measurement{}, invalid
	}
	prefix := "reader=" + p.Reader + " primary=web " + p.Web + " secondary="
	suffix := " control=web " + p.Web
	if !strings.HasPrefix(rest, prefix) || !strings.HasSuffix(rest, suffix) {
		return measurement{}, invalid
	}
	value := strings.TrimSuffix(strings.TrimPrefix(rest, prefix), suffix)
	reply := value == "web "+p.Web
	if !reply && value != "wget: download timed out" {
		return measurement{}, invalid
	}
	// The fixture is pinned for one unchanged policy window. Cluster Desk
	// independently matches this identity against the current interface on read.
	return measurement{p.Observation, p.Observation, at, "Isolated KubeVirt guest pair", []check{{true, true}, {false, reply}}}, nil
}

func run() error {
	raw, err := os.ReadFile("/fixture/pin.json")
	if err != nil {
		return err
	}
	var p pin
	if err = json.Unmarshal(raw, &p); err != nil {
		return err
	}
	client := http.Client{Timeout: 5 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := client.Get("http://reader.lab.svc:8080/")
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	line, err := io.ReadAll(io.LimitReader(resp.Body, 1025))
	if err != nil || len(line) > 1024 || resp.StatusCode != http.StatusOK {
		return errors.New("guest status unavailable")
	}
	m, err := parse(p, string(line), time.Now().Unix())
	if err != nil {
		return err
	}
	out, err := json.Marshal([]measurement{m})
	if err != nil {
		return err
	}
	return os.WriteFile("/measurements/measurements.json", out, 0600)
}
func main() {
	if err := run(); err != nil {
		log.Fatal(err)
	}
}
