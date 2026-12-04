package node

import (
	"bufio"
	"context"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"io"
	"net"
	"strings"
	"testing"
	"time"

	"github.com/nwverse/persona/server/internal/host"
)

// Through the host, including its capability declaration and colored screen
// route; the transport is a named pipe on Windows and a Unix socket elsewhere.
func TestHerdrCorePhoneStreamAndColor(t *testing.T) {
	n, hc := hcSession(t)
	hc.handle("hello", func(map[string]any) any {
		return map[string]any{"features": []string{"framed", "attach", "resize_notifications"}}
	})
	hc.framed = func(c net.Conn, r *bufio.Reader) {
		_ = c.SetDeadline(time.Now().Add(time.Second))
		var header [9]byte
		if _, err := io.ReadFull(r, header[:]); err != nil {
			return
		}
		data := make([]byte, int(binary.LittleEndian.Uint32(header[5:])))
		if _, err := io.ReadFull(r, data); err != nil {
			return
		}
		var req struct {
			ID     int            `json:"id"`
			Params map[string]any `json:"params"`
		}
		_ = json.Unmarshal(data, &req)
		if req.Params["observe"] != true || req.Params["history"] != float64(0) {
			return
		}
		send := func(ch uint32, kind byte, p []byte) {
			b := make([]byte, 9+len(p))
			binary.LittleEndian.PutUint32(b, ch)
			b[4] = kind
			binary.LittleEndian.PutUint32(b[5:], uint32(len(p)))
			copy(b[9:], p)
			_, _ = c.Write(b)
		}
		send(0, 0, []byte(`{"jsonrpc":"2.0","id":2,"result":{"channel":3,"resize_notifications":true,"terminal":{"cols":120,"rows":40}}}`))
		send(3, 0, []byte("\x18\x1b[H\x1b[31mcolored phone\x1b[0m\x1b[?9001l"))
		_, _ = io.Copy(io.Discard, r)
	}
	h, ref, err := n.paneHost("herdr-core:t1")
	if err != nil {
		t.Fatal(err)
	}
	stream := h.(host.Streamer)
	if !stream.CanObserve() || h.(host.PlainScreen).PlainScreen() {
		t.Fatal("capabilities not advertised")
	}
	if w, r, err := stream.PaneSize(context.Background(), ref); err != nil || w != 120 || r != 40 {
		t.Fatalf("size=%dx%d %v", w, r, err)
	}
	text, err := h.Read(context.Background(), ref, host.ReadOpts{ANSI: true})
	if err != nil || !strings.Contains(text, "\x1b[31mcolored phone") {
		t.Fatalf("color=%q %v", text, err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	var got host.Frame
	err = stream.Observe(ctx, ref, 1, 1, func(f host.Frame) { got = f; cancel() })
	b, _ := base64.StdEncoding.DecodeString(got.Data)
	if !got.Full || got.Width != 120 || got.Height != 40 || !strings.Contains(string(b), "colored phone") {
		t.Fatalf("stream=%+v %v", got, err)
	}
	if h.(host.TextTyper).CanTypeText() {
		t.Fatal("unsafe typing enabled")
	}
	if err := h.SendText(context.Background(), ref, "draft"); !errors.Is(err, host.ErrUnsupported) {
		t.Fatalf("typing=%v", err)
	}
}
