package httpapi

import (
	"net/http"
	"time"

	"github.com/gorilla/websocket"
)

func (r *Router) handleTerminalWS(w http.ResponseWriter, req *http.Request) {
	if !websocket.IsWebSocketUpgrade(req) {
		writeError(r.logger, w, http.StatusBadRequest, r.requestID(req), "INVALID_REQUEST", "websocket upgrade required", nil)
		return
	}
	upgrader := websocket.Upgrader{}
	conn, err := upgrader.Upgrade(w, req, nil)
	if err != nil {
		return
	}
	defer conn.Close()
	events, unsubscribe := r.manager.Subscribe()
	defer unsubscribe()
	conn.SetReadLimit(1024)
	// A reader is required even on an output-only socket to process pongs and close frames.
	done := make(chan struct{})
	go func() {
		defer close(done)
		refresh := func(string) error { return conn.SetReadDeadline(time.Now().Add(90 * time.Second)) }
		conn.SetPongHandler(refresh)
		_ = refresh("")
		for {
			if _, _, err := conn.NextReader(); err != nil {
				return
			}
		}
	}()
	ping := time.NewTicker(30 * time.Second)
	defer ping.Stop()
	for {
		select {
		case <-done:
			return
		case <-ping.C:
			if conn.WriteControl(websocket.PingMessage, nil, time.Now().Add(5*time.Second)) != nil {
				return
			}
		case event, ok := <-events:
			if !ok {
				return
			}
			_ = conn.SetWriteDeadline(time.Now().Add(10 * time.Second))
			if conn.WriteJSON(event) != nil {
				return
			}
		}
	}
}
