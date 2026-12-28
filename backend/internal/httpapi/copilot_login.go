package httpapi

import (
	"context"
	"errors"
	"time"

	"github.com/athanasius/arda-web-gateway/backend/internal/config"
	"github.com/athanasius/arda-web-gateway/backend/internal/gateway"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// loginQuietMS is the pause that ends a menu page. The banner comes in pieces.
const loginQuietMS = 700

var (
	errRedial        = errors.New("the last connection was opened a moment ago. Wait a few seconds, and do not reconnect in a loop")
	errHiddenPrompt  = errors.New("the game is waiting for private input, so ordinary commands are not sent. Read hidden_input. A password goes in arda_send.password, or the player types it in the terminal")
	errPasswordAlone = errors.New("password must be one string and the only line in the call. Nothing was sent")
)

// addCopilotTools registers what a copilot does differently from a local agent:
// it can dial, and it can answer a password prompt.
func addCopilotTools(server *mcp.Server, cfg config.Config, manager *gateway.Manager, snapshots stateSnapshotter, remote *remoteAgent,
	sendTool *mcp.Tool, send mcp.ToolHandlerFor[sendInput, readResult]) {
	mcp.AddTool(server, sendTool, forAgent(remote, func(ctx context.Context, req *mcp.CallToolRequest, in copilotSendInput) (*mcp.CallToolResult, readResult, error) {
		if in.Password == nil {
			res, out, err := send(ctx, req, in.sendInput)
			if errors.Is(err, gateway.ErrPrivateInput) {
				err = errHiddenPrompt
			}
			return res, out, err
		}
		line, ok := in.Password.(string)
		if !ok || in.Command != nil || in.Commands != nil || in.paced() || in.WaitMS < 0 || in.WaitMS > maxWaitMS {
			return nil, readResult{}, errPasswordAlone
		}
		r, err := manager.EnqueuePassword(remote.seat, in.SessionID, line)
		if err != nil {
			return nil, readResult{}, err
		}
		ticket := r.Tickets[0]
		select {
		case <-ticket.Left():
		case <-ctx.Done():
			return nil, readResult{}, ctx.Err()
		}
		if !ticket.Sent() {
			// The player was quicker, or the connection has closed.
			return nil, readResult{}, gateway.ErrHiddenAnswered
		}
		// Even without wait_ms, say whether the game took the password.
		wait := max(in.WaitMS, 3000)
		out := readTurn(ctx, manager, snapshots, readInput{After: r.Cursor, WaitMS: wait, QuietMS: loginQuietMS}, in.SessionID)
		out.Queued = 1
		return nil, out, nil
	}))
	mcp.AddTool(server, &mcp.Tool{Name: "arda_connect", Description: "Open the game connection if it is closed. An open one stays as it is. Read the welcome menu next. Only the player can disconnect."},
		func(context.Context, *mcp.CallToolRequest, struct{}) (*mcp.CallToolResult, sessionStatusPayload, error) {
			if st := manager.Status(); st.Connected && !remote.seat.Revoked() {
				return nil, toSessionStatusPayload(st), nil
			}
			st, err := remote.connect(func() (gateway.Status, error) {
				return manager.ConnectSeat(remote.seat, cfg.MUDHost, cfg.MUDPort)
			})
			if errors.Is(err, gateway.ErrSessionAlreadyConnected) {
				err = nil
			}
			return nil, toSessionStatusPayload(st), err
		})
}

// connect keeps a confused agent from dialing the game over and over.
func (a *remoteAgent) connect(dial func() (gateway.Status, error)) (gateway.Status, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.seat.Revoked() {
		return gateway.Status{}, gateway.ErrSeatRevoked
	}
	if time.Since(a.dialed) < a.redial {
		return gateway.Status{}, errRedial
	}
	st, err := dial()
	if !errors.Is(err, gateway.ErrSessionAlreadyConnected) {
		a.dialed = time.Now()
	}
	return st, err
}
