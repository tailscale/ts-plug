// Copyright (c) Tailscale Inc & AUTHORS
// SPDX-License-Identifier: BSD-3-Clause

package main

import (
	"context"
	"net"
	"sort"
	"sync"
	"testing"
	"time"
)

func TestServeDNSQueryNotShared(t *testing.T) {
	conn, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	queries := []string{"query-one", "query-two"}

	var (
		wg      sync.WaitGroup
		started sync.WaitGroup
		release = make(chan struct{})
		mu      sync.Mutex
		got     []string
	)
	wg.Add(len(queries))
	started.Add(len(queries))
	go func() {
		started.Wait()
		close(release)
	}()

	done := make(chan struct{})
	go func() {
		defer close(done)
		serveDNS(ctx, conn, func(query []byte, _ net.Addr) {
			defer wg.Done()
			started.Done()
			// Wait until every query has been read, as a slow upstream
			// dial would, before looking at our query.
			<-release
			mu.Lock()
			got = append(got, string(query))
			mu.Unlock()
		})
	}()

	client, err := net.Dial("udp", conn.LocalAddr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	for _, q := range queries {
		if _, err := client.Write([]byte(q)); err != nil {
			t.Fatal(err)
		}
	}

	waited := make(chan struct{})
	go func() {
		wg.Wait()
		close(waited)
	}()
	select {
	case <-waited:
	case <-time.After(10 * time.Second):
		t.Fatal("timeout waiting for handlers")
	}

	sort.Strings(got)
	if len(got) != len(queries) || got[0] != queries[0] || got[1] != queries[1] {
		t.Errorf("handlers saw %q, want %q", got, queries)
	}

	cancel()
	conn.Close()
	<-done
}
