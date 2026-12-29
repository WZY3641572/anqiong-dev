package scan

import (
	"bufio"
	"context"
	"fmt"
	"net"
	"net/http"
	"testing"
	"time"
)

// TestDoStopsAtSwitchingProtocolsHandshake 防止回归：101 协议升级后的连接是长连接，
// 通用 Fetcher 不能对升级流调用 io.ReadAll 等待 EOF，否则目标保持连接就会永久挂起任务。
func TestDoStopsAtSwitchingProtocolsHandshake(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	stop := make(chan struct{})
	go func() {
		conn, err := ln.Accept()
		if err != nil {
			return
		}
		defer conn.Close()
		req, err := http.ReadRequest(bufio.NewReader(conn))
		if err != nil {
			return
		}
		_ = req.Body.Close()
		_, _ = fmt.Fprint(conn, "HTTP/1.1 101 Switching Protocols\r\nConnection: Upgrade\r\nUpgrade: websocket\r\nSec-WebSocket-Accept: test\r\n\r\n")
		<-stop
	}()
	defer func() {
		close(stop)
		_ = ln.Close()
	}()

	f := NewFetcher(nil, time.Second, "quiet")
	ctx, cancel := context.WithTimeout(context.Background(), 800*time.Millisecond)
	defer cancel()
	start := time.Now()
	resp, err := f.Do(ctx, http.MethodGet, "http://"+ln.Addr().String()+"/cli/ws",
		map[string]string{"Connection": "Upgrade", "Upgrade": "websocket"}, nil, 64*1024)
	elapsed := time.Since(start)
	if err != nil {
		t.Fatalf("Do: %v", err)
	}
	if resp.Status != http.StatusSwitchingProtocols {
		t.Fatalf("status = %d, want 101", resp.Status)
	}
	if len(resp.Body) != 0 {
		t.Fatalf("101 upgraded stream should not be read as body, got %d bytes", len(resp.Body))
	}
	if elapsed > 600*time.Millisecond {
		t.Fatalf("Do blocked %s on upgraded stream, want handshake-only return", elapsed)
	}
}
