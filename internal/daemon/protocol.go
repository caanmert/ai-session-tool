// Package daemon serves one user's workspace on a machine to other machines:
// a long-running process that owns the agents, so their turns keep running
// while no client is connected, and the proxy that relays one connection to
// it. The protocol is JSON-RPC 2.0, one message per line (see internal/rpc).
//
// A client first calls initialize with the protocol version it speaks. The
// workspace's methods are then workspace/<Name>, with their arguments as a
// JSON array in parameter order, and events arrive as workspace/event
// notifications. daemon/status and daemon/shutdown work before initialize,
// so a newer ais can manage an older daemon.
package daemon

import "encoding/json"

// ProtocolVersion is the protocol this ais speaks. A daemon and a client
// work together only when their versions are equal. Raise it when a change
// would break an older peer.
const ProtocolVersion = 1

// Methods and notifications.
const (
	MethodInitialize = "initialize"
	MethodStatus     = "daemon/status"
	MethodShutdown   = "daemon/shutdown"
	MethodPing       = "$/ping"
	// WorkspacePrefix precedes a workspace method's name.
	WorkspacePrefix = "workspace/"
	// NotifyEvent carries a workspace event, such as "schedule:started".
	NotifyEvent = "workspace/event"
)

// ClientInfo names a client in logs.
type ClientInfo struct {
	Name    string `json:"name"`
	Version string `json:"version"`
}

// InitializeParams is what a client sends first.
type InitializeParams struct {
	ProtocolVersion int        `json:"protocolVersion"`
	Client          ClientInfo `json:"client"`
	// Capabilities name optional features the client supports. Within one
	// protocol version, a new feature is added as a capability, so either
	// side can tell whether the other has it.
	Capabilities []string `json:"capabilities,omitempty"`
}

// Capabilities a daemon of this protocol offers.
const (
	// CapabilityEvents: the daemon sends workspace/event notifications.
	CapabilityEvents = "events"
	// CapabilityCancel: the daemon honors $/cancelRequest.
	CapabilityCancel = "cancel"
)

// InitializeResult describes the daemon.
type InitializeResult struct {
	ProtocolVersion int `json:"protocolVersion"`
	// Version is the daemon's ais version.
	Version string `json:"version"`
	OS      string `json:"os"`
	Arch    string `json:"arch"`
	// Methods are the workspace methods offered, without the prefix.
	Methods []string `json:"methods"`
	// Capabilities name the optional features the daemon offers.
	Capabilities []string `json:"capabilities"`
}

// IncompatibleData accompanies a CodeIncompatible error.
type IncompatibleData struct {
	ProtocolVersion int    `json:"protocolVersion"`
	Version         string `json:"version"`
}

// Status says what a daemon is doing.
type Status struct {
	ProtocolVersion int    `json:"protocolVersion"`
	Version         string `json:"version"`
	PID             int    `json:"pid"`
	// Clients counts the open connections, including the one asking.
	Clients int `json:"clients"`
	// Running counts conversations and terminals still working.
	Running int `json:"running"`
	// Schedules counts the scheduled tasks that are switched on.
	Schedules int `json:"schedules"`
	// Warmups counts the agents set to start a usage window before work.
	Warmups int `json:"warmups,omitempty"`
	// Backlog counts the jobs waiting for leftover weekly usage.
	Backlog int `json:"backlog,omitempty"`
}

// ShutdownParams asks a daemon to stop. Without Force it stops only when
// nothing is running.
type ShutdownParams struct {
	Force bool `json:"force"`
}

// Event is a workspace event.
type Event struct {
	Name string          `json:"name"`
	Data json.RawMessage `json:"data,omitempty"`
}
