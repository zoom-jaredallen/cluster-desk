package app

import (
	"crypto/sha256"
	"fmt"
	"os"
	"reflect"
	"runtime"
	"testing"
	"time"

	"clusterdesk.local/clusterdesk/internal/state"
)

// Compare display acceptance and values with the full ownership reader.
// Include duplicate field names and escapes accepted by encoding/json.
func TestRemoteDisplayJournalParity(t *testing.T) {
	d := statusFixture(t, 100)
	for _, raw := range []string{
		`{}`, `null`, `{"Owned":null}`, `{"Owned":{}}`, `{"Owned":{},"Tags":null}`,
		`{"Owned":{},"Owned":null}`, `{"Owned":null,"owned":{"x":null}}`,
		`{"Owned":{"k":"{\"bad\":true}","escaped\\key":"\u0061","a:b":"x,y"},"Tags":{"x":null}}`,
		`{"Owned":{},"Status":{"count":9,"error":"example"},"VerifiedTag":"ok","future":[1]}`,
		`{"Owned":{},"Status":{"count":"bad"}}`, `{"Owned":{},"VerifiedTag":1}`,
		`{"Owned":{},"tags":{"nested": {}}}`, `{"Owned":{"x":false}}`, `{"Owned":{},"Tags":[]}`,
		`{"Owned":{"x":"ok","x":2}}`, `{"Owned":{"x":["v"]}}`, `{"Owned":{"x":}}`,
		`{"Owned":{"x":"ok"}} trailing`, `{"Owned":true}`, `{"Owned":{"a":"b"},"Tags":42}`,
	} {
		deskOK(t, d.db.Update(func(tx state.Tx) error { return tx.Put(state.Meta, d.remote.id, []byte(raw)) }))
		expected, err := d.journal()
		actual, readErr := d.remoteStatus()
		if (err != nil) != (readErr != nil) {
			t.Fatalf("display and ownership validation differ for %s", raw)
		}
		if err == nil {
			expected.Status.Destination = d.remote.destination
			if !reflect.DeepEqual(*actual, expected.Status) {
				t.Fatal("display differs from committed journal")
			}
		}
	}
}

func TestRemoteStatusSyntheticPolling(t *testing.T) {
	s, _, now := remoteFixture(t)
	d := s.Desk
	hits, misses := 0, 0
	for i := range 3 {
		_, err := d.saveBackup(now)
		deskOK(t, err)
		deskOK(t, d.syncRemote(t.Context(), now, true))
		for range 20 {
			previous := d.remote.summary.Load()
			status, err := d.remoteStatus()
			deskOK(t, err)
			if status.Count != i+1 {
				t.Fatal("incorrect committed count")
			}
			if previous == d.remote.summary.Load() {
				hits++
			} else {
				misses++
			}
		}
		now = now.Add(time.Hour)
	}
	if hits != 57 || misses != 3 {
		t.Fatalf("hits=%d misses=%d", hits, misses)
	}
}

func BenchmarkRemoteStatusPaths(b *testing.B) {
	for _, n := range []int{100, 10001, 87600} {
		b.Run(fmt.Sprint(n), func(b *testing.B) {
			d := statusFixture(b, n)
			_, err := d.remoteStatus()
			deskOK(b, err)
			file, err := os.Stat(d.path)
			deskOK(b, err)
			measure := func(b *testing.B, desk *Desk) {
				s, err := desk.remoteStatus()
				if err != nil || s.Count != n || len(s.Backups) != 100 {
					b.Fatal("incomplete status")
				}
			}
			for _, mode := range []string{"hit", "miss", "reopen"} {
				b.Run(mode, func(b *testing.B) {
					b.ReportAllocs()
					for b.Loop() {
						switch mode {
						case "reopen":
							b.StopTimer()
							deskOK(b, d.Close())
							current, _, err := OpenDesk(d.path, "", d.keyFile)
							deskOK(b, err)
							deskOK(b, current.enableRemote(&testBucket{}, d.remote.destination, 30, 7))
							d = current
							b.StartTimer()
						case "miss":
							d.remote.summary.Store(nil)
						}
						measure(b, d)
					}
					b.ReportMetric(float64(file.Size()), "db-B")
				})
			}
			defer d.Close()
			b.Run("hash", func(b *testing.B) {
				deskOK(b, d.db.View(func(tx state.Tx) error {
					raw := tx.Get(state.Meta, d.remote.id)
					b.SetBytes(int64(len(raw)))
					b.ReportAllocs()
					for b.Loop() {
						_ = sha256.Sum256(raw)
					}
					b.ReportMetric(float64(len(raw)), "journal-B")
					return nil
				}))
			})
			b.Run("receipts", func(b *testing.B) {
				b.ReportAllocs()
				for b.Loop() {
					deskOK(b, d.db.View(func(tx state.Tx) error { return d.uploadReceipts(tx, nil) }))
				}
			})
		})
	}
}

func FuzzRemoteDisplayAcceptance(f *testing.F) {
	for _, sample := range []string{
		`{}`, `{"k":"value","null":null}`, `{"key":"\u0000\\\""}`, `{"a":false}`, `{"x":[]}`, `null`, `{"x":1},"Owned":{}`,
	} {
		f.Add(sample)
	}
	f.Fuzz(func(t *testing.T, object string) {
		raw := []byte(`{"Owned":` + object + `,"Tags":` + object + `}`)
		journal, fullErr := readRemoteJournal(raw)
		status, displayErr := readRemoteDisplay(raw)
		if (fullErr == nil) != (displayErr == nil) || (fullErr == nil && !reflect.DeepEqual(journal.Status, status)) {
			t.Fatal("ownership and display decoders disagree")
		}
	})
}

// Measure retained heap separately from transient allocations. This is a
// process-wide sample, so use an isolated benchmark process for comparison.
func BenchmarkRemoteStatusRetention(b *testing.B) {
	d := statusFixture(b, 87600)
	live := func() int64 {
		runtime.GC()
		var stats runtime.MemStats
		runtime.ReadMemStats(&stats)
		return int64(stats.HeapAlloc)
	}
	before := live()
	for b.Loop() {
		d.remote.summary.Store(nil)
		_, err := d.remoteStatus()
		deskOK(b, err)
	}
	b.ReportMetric(float64(live()-before), "heap-delta-B")
	runtime.KeepAlive(d)
}
