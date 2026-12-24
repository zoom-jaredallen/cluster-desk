package app

import (
	"context"
	"strconv"
	"testing"

	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
)

func TestRuntimeRejectsCursorCycle(t *testing.T) {
	n := 0
	err := runtimePages(t.Context(), func(meta.ListOptions) (string, error) { n++; return []string{"a", "b", "a", ""}[n-1], nil })
	if err == nil || n != 3 {
		t.Fatalf("read %d pages, error %v", n, err)
	}
}

func TestLonghornRejectsMissingItems(t *testing.T) {
	err := longhornPages(t.Context(), "", func(context.Context, meta.ListOptions) ([]string, string, error) { return nil, "", nil }, func(*string) error { return nil })
	if err == nil {
		t.Fatal("nil evidence accepted")
	}
}

func TestRuntimePageBudgetAndCancellation(t *testing.T) {
	calls := 0
	read := func(opts meta.ListOptions) (string, error) { calls++; return strconv.Itoa(calls), nil }
	if err := runtimePages(t.Context(), read); err == nil || calls != 100 {
		t.Fatalf("calls %d err %v", calls, err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if err := runtimePages(ctx, read); err != context.Canceled || calls != 100 {
		t.Fatalf("calls %d err %v", calls, err)
	}
}

func TestRecoveryPageBudgetAndCancellation(t *testing.T) {
	for _, tc := range []struct {
		name                  string
		stop                  bool
		size                  int
		wantCalls, wantVisits int
		wantErr               error
	}{
		{"max pages", false, 1, recoveryMaxPages, recoveryMaxPages, errReadBudget},
		{"oversize", false, recoveryPageSize + 1, 1, 0, errBadPage},
		{"cancel before visiting", true, 1, 1, 0, context.Canceled},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			calls, visits := 0, 0
			err := recoveryEach(ctx, func(opts meta.ListOptions) ([]int, string, error) {
				if opts.Limit != recoveryPageSize {
					t.Fatalf("unexpected page size %d", opts.Limit)
				}
				calls++
				if tc.stop {
					cancel()
				}
				return make([]int, tc.size), strconv.Itoa(calls), nil
			}, func(int) error { visits++; return nil })
			if calls != tc.wantCalls || visits != tc.wantVisits || err != tc.wantErr {
				t.Fatalf("calls %d visits %d err %v", calls, visits, err)
			}
		})
	}
}
