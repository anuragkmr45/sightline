package cv

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gorilla/websocket"
)

type workerReadGate struct {
	frameSize int
	read      chan struct{}
	resume    chan struct{}
}

type gatedWorkerConn struct {
	net.Conn
	gate atomic.Pointer[workerReadGate]
}

func (c *gatedWorkerConn) Read(p []byte) (int, error) {
	n, err := c.Conn.Read(p)
	if n != 0 {
		if gate := c.gate.Swap(nil); gate != nil {
			// Wait for the complete frame even if TCP delivers it in pieces.
			if n < gate.frameSize && err == nil {
				var rest int
				rest, err = io.ReadFull(c.Conn, p[n:gate.frameSize])
				n += rest
			}
			close(gate.read)
			<-gate.resume
		}
	}
	return n, err
}

type gatedWorkerListener struct {
	net.Listener
	connections chan *gatedWorkerConn
}

func (l *gatedWorkerListener) Accept() (net.Conn, error) {
	conn, err := l.Listener.Accept()
	if err != nil {
		return nil, err
	}
	wrapped := &gatedWorkerConn{Conn: conn}
	l.connections <- wrapped
	return wrapped, nil
}

func TestWorkerShutdownFinishesInFlightAdmission(t *testing.T) {
	for _, interrupted := range []bool{false, true} {
		name := "drain"
		if interrupted {
			name = "interrupted"
		}
		t.Run(name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), alertTestTimeout)
			defer cancel()
			wait := func(ch <-chan struct{}, message string) {
				t.Helper()
				select {
				case <-ch:
				case <-ctx.Done():
					t.Fatal(message)
				}
			}
			bus := NewCVEventBus()
			registry := NewCVWorkerRegistry(bus, nil)
			outbox, err := OpenAlertOutbox(filepath.Join(t.TempDir(), "outbox.db"), discardAlertStore{})
			if err != nil {
				t.Fatal(err)
			}
			registry.SetAlertOutbox(outbox)
			defer func() {
				cleanup, stop := context.WithTimeout(context.Background(), alertTestTimeout)
				defer stop()
				_ = registry.ShutdownAlerts(cleanup)
			}()
			server := httptest.NewUnstartedServer(http.HandlerFunc(registry.HandleWebSocket))
			listener := &gatedWorkerListener{Listener: server.Listener, connections: make(chan *gatedWorkerConn, 4)}
			server.Listener = listener
			server.Start()
			defer server.Close()
			endpoint := "ws" + strings.TrimPrefix(server.URL, "http")
			dial := func() (*websocket.Conn, *gatedWorkerConn) {
				t.Helper()
				conn, _, err := websocket.DefaultDialer.DialContext(ctx, endpoint, nil)
				if err != nil {
					t.Fatal(err)
				}
				t.Cleanup(func() { conn.Close() })
				return conn, <-listener.connections
			}

			active, wire := dial()
			if err := active.WriteJSON(map[string]any{"type": "register", "data": RegisterMessage{WorkerID: "sightline/ppe_detection"}}); err != nil {
				t.Fatal(err)
			}
			active.SetReadDeadline(time.Now().Add(5 * time.Second))
			var ack WSMessage
			if err := active.ReadJSON(&ack); err != nil || ack.Type != "registered" {
				t.Fatalf("register: %v, %s", err, ack.Type)
			}
			idle, _ := dial() // This hijacked connection is still waiting to register.

			payload := []byte(`{"type":"event","data":{"agent_id":"a","data":{},"metadata":{"event_id":"inflight","agent_type":"ppe","has_violations":true}}}`)
			frameSize := len(payload) + 6 // Frame header and client mask.
			if len(payload) >= 126 {
				frameSize += 2
			}
			gate := &workerReadGate{frameSize: frameSize, read: make(chan struct{}), resume: make(chan struct{})}
			release := sync.OnceFunc(func() { close(gate.resume) })
			defer release()
			wire.gate.Store(gate)
			if err := active.WriteMessage(websocket.TextMessage, payload); err != nil {
				t.Fatal(err)
			}
			wait(gate.read, "the worker's frame did not arrive")

			closeCtx, stop := context.WithCancel(ctx)
			defer stop()
			closed := make(chan error, 1)
			go func() { closed <- registry.ShutdownAlerts(closeCtx) }()
			wait(registry.ingressStopping, "shutdown did not stop ingress")
			idle.SetReadDeadline(time.Now().Add(time.Second))
			if _, _, err := idle.ReadMessage(); err == nil {
				t.Fatal("idle worker connection stayed open")
			} else if err, ok := err.(net.Error); ok && err.Timeout() {
				t.Fatalf("idle worker read was not interrupted: %v", err)
			}
			late, response, err := websocket.DefaultDialer.DialContext(ctx, endpoint, nil)
			if late != nil {
				late.Close()
			}
			if response != nil {
				defer response.Body.Close()
			}
			if err == nil || response == nil || response.StatusCode != http.StatusServiceUnavailable {
				t.Fatalf("late connection was not rejected: %v, %v", response, err)
			}
			if interrupted {
				stop()
				if err := <-closed; !errors.Is(err, context.Canceled) {
					t.Fatalf("interrupted shutdown did not report cancellation: %v", err)
				}
			}
			if !outbox.stats().Available {
				t.Fatal("outbox sealed before the in-flight alert could be admitted")
			}
			release()
			wait(outbox.done, "outbox did not finish after the receiver exited")
			if !interrupted {
				if err := <-closed; err != nil {
					t.Fatalf("shutdown did not drain: %v", err)
				}
			}
			events := bus.GetWorkerEvents(0)
			stats := outbox.stats()
			if len(events) != 1 || events[0].EventID != "inflight" || events[0].SuppressAlert ||
				stats.Available || stats.Pending+stats.Success != 1 || (!interrupted && stats.Success != 1) {
				t.Fatalf("in-flight alert was not admitted: events=%+v stats=%+v", events, stats)
			}
		})
	}
}
